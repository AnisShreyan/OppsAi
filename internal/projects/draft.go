package projects

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/AnisShreyan/OppsAi/internal/ai"
	"github.com/AnisShreyan/OppsAi/internal/api"
	"github.com/AnisShreyan/OppsAi/internal/platform"
)

const maxDraftContent = 96 << 10

var draftPathPart = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,100}$`)

type draftFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

type draft struct {
	Files []draftFile `json:"files"`
}

func (h Handler) canDraft() bool {
	return runtime.GOOS == "linux" && h.Generate != nil && h.AIConnected != nil && h.AIConnected()
}

func (h Handler) draftPrompt(w http.ResponseWriter, r *http.Request) (kind, prompt string, ok bool) {
	var input struct{ Brief, Kind string }
	if !api.Decode(w, r, &input) {
		return "", "", false
	}
	brief := strings.TrimSpace(input.Brief)
	if brief == "" || len(brief) > 8000 {
		api.Error(w, http.StatusBadRequest, "describe the project in 1–8000 bytes")
		return "", "", false
	}
	requirement := map[string]string{
		"static":    "Build a complete static site with a root index.html and browser-ready assets. Do not require a build step.",
		"container": "Build a runnable web app or API with a root Dockerfile and all source files. Listen on 0.0.0.0:8080 by default, return HTTP 2xx on GET /, and support runtime UID/GID 65532. Use a single independently runnable container. Use relative browser asset and API links so the app can run below a URL prefix.",
		"stack":     "Build a complete OppsAi managed stack. Include a root Dockerfile for the HTTP app and oppsai-stack.json in the form {\"services\":[\"worker\"]}. List 1–3 extra services with unique lowercase names. Each service needs its own Dockerfile and self-contained build context under services/<name>/. All containers run as UID/GID 65532 and share localhost. The main app listens on 0.0.0.0:8080; only its port is published. Allocate distinct ports. Services must tolerate startup ordering with bounded retries and use ephemeral data. Have GET / return HTTP 2xx only when required dependencies are ready. OppsAi passes runtime environment variables to the main app only. Use relative browser asset and API links so the app can run below a URL prefix. Include a README with the structure and setup steps.",
		"compose":   "Build a multi-service app with a root compose.yaml and all application sources, recipes, configuration examples and README setup steps. Use named volumes, avoid host mounts and privileged settings, and use environment placeholders for secrets.",
	}[input.Kind]
	if requirement == "" {
		api.Error(w, http.StatusBadRequest, "select a valid project type")
		return "", "", false
	}
	if !h.canDraft() {
		api.Error(w, http.StatusServiceUnavailable, "connect the AI assistant to generate a project")
		return "", "", false
	}
	return input.Kind, requirement + " Return complete text files only, with relative paths. Keep the draft within 32 files and 96 KiB. Use placeholders for secrets. Project brief follows:\n" + brief, true
}

func (h Handler) generateDraft(w http.ResponseWriter, r *http.Request) {
	kind, prompt, ok := h.draftPrompt(w, r)
	if !ok {
		return
	}
	proposal, status, err := h.runDraft(r.Context(), kind, prompt)
	if err != nil {
		api.Error(w, status, err.Error())
		return
	}
	api.JSON(w, http.StatusOK, proposal)
}

func (h Handler) runDraft(ctx context.Context, kind, prompt string) (draft, int, error) {
	outcome := "failed"
	defer func() {
		if h.Audit.DB != nil {
			_ = h.Audit.RecordContext(ctx, "project.draft", kind, outcome)
		}
	}()
	text := map[string]any{"type": "string"}
	schema := map[string]any{
		"type": "object", "required": []string{"files"}, "additionalProperties": false,
		"properties": map[string]any{"files": map[string]any{"type": "array", "items": map[string]any{
			"type": "object", "required": []string{"path", "content"}, "additionalProperties": false,
			"properties": map[string]any{"path": text, "content": text},
		}}},
	}
	result, err := h.Generate(ctx, prompt, schema)
	if err != nil {
		return draft{}, ai.BuildErrorStatus(err), err
	}
	decoder := json.NewDecoder(strings.NewReader(result))
	decoder.DisallowUnknownFields()
	var proposal draft
	if decoder.Decode(&proposal) != nil || decoder.Decode(new(any)) != io.EOF || !validDraft(kind, proposal.Files) {
		return draft{}, http.StatusUnprocessableEntity, errors.New("Codex returned an incomplete or invalid draft. Try a narrower brief or generate it again.")
	}
	outcome = "success"
	return proposal, http.StatusOK, nil
}

func validDraftPath(raw string) (string, bool) {
	key := strings.ToLower(raw)
	if len(raw) > 240 {
		return "", false
	}
	for part := range strings.SplitSeq(key, "/") {
		if !draftPathPart.MatchString(part) || part == "." || part == ".." || part == ".git" || part == ".oppsai" {
			return "", false
		}
	}
	return key, true
}

func validDraft(kind string, files []draftFile) bool {
	required := map[string]string{"static": "index.html", "container": "Dockerfile", "compose": "compose.yaml", "stack": platform.StackManifestName}[kind]
	if required == "" || len(files) < 1 || len(files) > 32 {
		return false
	}
	names := make(map[string]bool, len(files))
	size := 0
	hasRequired := false
	content := make(map[string]string, len(files))
	for _, file := range files {
		key, ok := validDraftPath(file.Path)
		if !ok || names[key] || strings.ContainsRune(file.Content, 0) {
			return false
		}
		names[key] = true
		content[file.Path] = file.Content
		size += len(file.Path) + len(file.Content)
		hasRequired = hasRequired || file.Path == required && strings.TrimSpace(file.Content) != ""
	}
	for name := range names {
		for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
			if names[parent] {
				return false
			}
		}
	}
	if !hasRequired || size > maxDraftContent {
		return false
	}
	if kind != "stack" {
		return true
	}
	manifest, err := platform.ReadStackManifest(strings.NewReader(content[platform.StackManifestName]))
	if err != nil || strings.TrimSpace(content["Dockerfile"]) == "" {
		return false
	}
	for _, service := range manifest.Services {
		if strings.TrimSpace(content["services/"+service+"/Dockerfile"]) == "" {
			return false
		}
	}
	return true
}

func (h Handler) saveDraft(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Name, Path, Kind string
		Files            []draftFile
	}
	if !api.DecodeLimit(w, r, &input, 640<<10) {
		return
	}
	input.Name = strings.TrimSpace(input.Name)
	if !validProjectIdentity(input.Name, input.Path) || !validDraft(input.Kind, input.Files) {
		api.Error(w, http.StatusBadRequest, "check the project name, directory, and draft files")
		return
	}
	project, err := h.publishDraft(r.Context(), input.Name, input.Path, input.Kind, input.Files)
	switch {
	case errors.Is(err, pathConflict):
		api.Error(w, http.StatusConflict, err.Error())
	case errors.Is(err, errUnregistered):
		h.record(r, "project.draft.save", input.Path, "unregistered")
		api.Error(w, http.StatusConflict, "the files were saved but registration failed. Import the folder from workspace discovery.")
	case err != nil:
		h.record(r, "project.draft.save", input.Path, "failed")
		api.Error(w, http.StatusUnprocessableEntity, "could not save the project draft")
	default:
		h.record(r, "project.draft.save", input.Path, "success")
		if h.QueueDeploy != nil && project.Runtime != "compose" {
			project.DeploymentQueued, project.DeployError = h.queueDeployment(r.Context(), project.ID)
		}
		api.JSON(w, http.StatusCreated, project)
	}
}

// draftGenerator returns source data without writing to the workspace.
type draftGenerator func(context.Context, string, map[string]any) (string, error)

func (h Handler) queueDeployment(parent context.Context, id string) (bool, string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 3*time.Second)
	defer cancel()
	if err := h.QueueDeploy(ctx, id); err != nil {
		return false, "Files saved, but the deployment could not be queued. Retry from Deployment."
	}
	return true, ""
}
