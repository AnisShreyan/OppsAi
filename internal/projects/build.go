package projects

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"strings"

	"github.com/AnisShreyan/OppsAi/internal/ai"
	"github.com/AnisShreyan/OppsAi/internal/api"
	"github.com/go-chi/chi/v5"
)

const (
	maxBuildFiles   = 32
	maxBuildContent = 96 << 10
	maxBuildContext = 40 << 10
)

type BuildUsage struct {
	InputTokens           int64  `json:"inputTokens"`
	CachedInputTokens     int64  `json:"cachedInputTokens"`
	OutputTokens          int64  `json:"outputTokens"`
	ReasoningOutputTokens int64  `json:"reasoningOutputTokens"`
	TotalTokens           int64  `json:"totalTokens"`
	ModelContextWindow    *int64 `json:"modelContextWindow,omitempty"`
}

type BuildFile struct {
	Path           string `json:"path"`
	Action         string `json:"action"`
	Content        string `json:"content"`
	Status         string `json:"status,omitempty"`
	CurrentContent string `json:"currentContent,omitempty"`
}

type projectBuilder func(context.Context, string, map[string]any, string, string) (string, *BuildUsage, error)

func (h Handler) canBuild() bool {
	return h.Build != nil && h.AIConnected != nil && h.AIConnected()
}

func (h Handler) buildProject(w http.ResponseWriter, r *http.Request) {
	project, err := h.lookupProject(r.Context(), chi.URLParam(r, "id"))
	if errors.Is(err, sql.ErrNoRows) {
		api.Error(w, http.StatusNotFound, "project not found")
		return
	}
	if err != nil {
		api.Error(w, http.StatusInternalServerError, "could not read project")
		return
	}
	var input struct{ Prompt, Model, Effort, Query string }
	if !api.Decode(w, r, &input) {
		return
	}
	prompt := strings.TrimSpace(input.Prompt)
	if prompt == "" || len(prompt) > 8000 || len(input.Model) > 128 || len(input.Effort) > 32 || len(input.Query) > 512 {
		api.Error(w, http.StatusBadRequest, "describe the build change in 1–8000 bytes")
		return
	}
	if !h.canBuild() {
		api.Error(w, http.StatusServiceUnavailable, "connect the AI assistant to build this project")
		return
	}
	search := strings.TrimSpace(input.Query)
	if search == "" {
		search = prompt
	}
	contextResult, err := h.retrieveProjectContext(r.Context(), project.Path, search, ragReturnLimit, maxBuildContext)
	if errors.Is(err, os.ErrNotExist) {
		api.Error(w, http.StatusNotFound, "project workspace directory not found")
		return
	}
	if err != nil {
		api.Error(w, http.StatusServiceUnavailable, "could not read project context")
		return
	}

	var b strings.Builder
	fmt.Fprintf(&b, "Project: %s (workspace folder: %s, detected runtime: %s)\n", project.Name, project.Path, project.Runtime)
	if len(contextResult.filePaths) > 0 {
		limit := min(len(contextResult.filePaths), 120)
		fmt.Fprintf(&b, "Existing files (%d total, showing %d):\n%s\n\n", contextResult.IndexedFiles, limit, strings.Join(contextResult.filePaths[:limit], "\n"))
	} else {
		b.WriteString("The project workspace is currently empty.\n\n")
	}
	if len(contextResult.Chunks) > 0 {
		b.WriteString("Retrieved project context:\n")
		for _, chunk := range contextResult.Chunks {
			fmt.Fprintf(&b, "--- %s (lines %d-%d) ---\n%s\n", chunk.Path, chunk.StartLine, chunk.EndLine, chunk.Snippet)
		}
		b.WriteByte('\n')
	}
	fmt.Fprintf(&b, "Ensure the project is immediately deployable on OppsAi:\n"+
		"- Static sites: provide a root index.html and browser-ready assets.\n"+
		"- APIs, web apps, or backend services (Node, Python, Go, Rust, PHP, etc.): provide a working root Dockerfile plus source files, bind to 0.0.0.0 using the PORT environment variable (default 8080), return HTTP 2xx on GET /, and run cleanly as non-root UID/GID 65532.\n"+
		"- Multi-service or full-stack apps (API + worker/cache/database): use an OppsAi managed stack with a root Dockerfile for the public HTTP app (0.0.0.0:8080, GET / 2xx), oppsai-stack.json in the form {\"services\":[\"worker\"]}, and services/<name>/Dockerfile for each companion (all UID/GID 65532 on shared localhost). Do not emit compose.yaml unless explicitly asked.\n"+
		"Use relative browser asset links, navigation and API URLs so the app works under a public /p/PROJECT_ID/ prefix on the VPS dashboard domain. Honor X-Forwarded-Prefix when creating redirects. Return a short build summary and complete file updates/creations (action=\"upsert\") or deletions (action=\"delete\", content=\"\") within 32 files and 96 KiB total. Paths must be relative to the project root itself (for example index.html, Dockerfile, package.json, src/main.go); never prefix paths with %s/. Only emit files you want created, updated, or deleted. Operator request:\n", project.Path)
	b.WriteString(prompt)

	text := map[string]any{"type": "string"}
	schema := map[string]any{
		"type": "object", "required": []string{"summary", "files"}, "additionalProperties": false,
		"properties": map[string]any{
			"summary": text,
			"files": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type": "object", "required": []string{"path", "action", "content"}, "additionalProperties": false,
					"properties": map[string]any{
						"path":    text,
						"action":  map[string]any{"type": "string", "enum": []string{"upsert", "delete"}},
						"content": text,
					},
				},
			},
		},
	}

	raw, usage, err := h.Build(r.Context(), b.String(), schema, strings.TrimSpace(input.Model), strings.TrimSpace(input.Effort))
	if err != nil {
		h.record(r, "project.build", project.Path, "failed")
		api.Error(w, ai.BuildErrorStatus(err), err.Error())
		return
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	var proposal struct {
		Summary string      `json:"summary"`
		Files   []BuildFile `json:"files"`
	}
	if decoder.Decode(&proposal) != nil || decoder.Decode(new(any)) != io.EOF ||
		strings.TrimSpace(proposal.Summary) == "" || !validBuildFiles(proposal.Files) {
		api.Error(w, http.StatusUnprocessableEntity, "Codex returned an incomplete or unsafe build proposal. Try a narrower prompt.")
		return
	}

	ws, root, err := h.openProjectRoot(project.Path)
	if err != nil {
		api.Error(w, http.StatusServiceUnavailable, "project workspace unavailable")
		return
	}
	defer ws.Close()
	defer root.Close()

	for index := range proposal.Files {
		item := &proposal.Files[index]
		current, exists := readExistingBuildFile(root, item.Path)
		item.CurrentContent = current
		switch {
		case item.Action == "delete":
			item.Status = "delete"
		case exists:
			item.Status = "update"
		default:
			item.Status = "create"
		}
	}
	h.record(r, "project.build", project.Path, "success")
	api.JSON(w, http.StatusOK, map[string]any{
		"summary":    proposal.Summary,
		"model":      strings.TrimSpace(input.Model),
		"usage":      usage,
		"context":    contextResult.Chunks,
		"searchMode": contextResult.SearchMode,
		"files":      proposal.Files,
	})
}

func (h Handler) applyBuild(w http.ResponseWriter, r *http.Request) {
	project, err := h.lookupProject(r.Context(), chi.URLParam(r, "id"))
	if errors.Is(err, sql.ErrNoRows) {
		api.Error(w, http.StatusNotFound, "project not found")
		return
	}
	if err != nil {
		api.Error(w, http.StatusInternalServerError, "could not read project")
		return
	}
	var input struct {
		Files []BuildFile `json:"files"`
	}
	if !api.DecodeLimit(w, r, &input, 640<<10) {
		return
	}
	if !validBuildFiles(input.Files) {
		api.Error(w, http.StatusBadRequest, "check the proposed file paths, actions, and sizes")
		return
	}
	ws, root, err := h.openProjectRoot(project.Path)
	if err != nil {
		api.Error(w, http.StatusServiceUnavailable, "project workspace unavailable")
		return
	}
	defer ws.Close()
	defer root.Close()

	appliedPaths := make([]string, 0, len(input.Files))
	for _, file := range input.Files {
		if err := r.Context().Err(); err != nil {
			api.Error(w, http.StatusConflict, "apply canceled")
			return
		}
		if file.Action == "delete" {
			if err := root.Remove(file.Path); err != nil && !errors.Is(err, os.ErrNotExist) {
				h.record(r, "project.build.apply", project.Path, "failed")
				api.Error(w, http.StatusUnprocessableEntity, "could not remove "+file.Path)
				return
			}
			appliedPaths = append(appliedPaths, file.Path)
			continue
		}
		if err := writeProjectBuildFile(root, file.Path, file.Content); err != nil {
			h.record(r, "project.build.apply", project.Path, "failed")
			api.Error(w, http.StatusUnprocessableEntity, "could not write "+file.Path)
			return
		}
		appliedPaths = append(appliedPaths, file.Path)
	}

	nextRuntime := detectRuntime(root)
	if nextRuntime != project.Runtime {
		if _, err := h.DB.ExecContext(r.Context(), "UPDATE projects SET runtime=? WHERE id=?", nextRuntime, project.ID); err != nil {
			api.Error(w, http.StatusInternalServerError, "files applied but the project runtime could not be updated")
			return
		}
	}
	h.record(r, "project.build.apply", project.Path, "success")
	response := map[string]any{
		"applied": len(appliedPaths),
		"runtime": nextRuntime,
		"files":   appliedPaths,
	}
	if h.QueueDeploy != nil && nextRuntime != "compose" {
		queued, message := h.queueDeployment(r.Context(), project.ID)
		response["deploymentQueued"] = queued
		if message != "" {
			response["deployError"] = message
		}
	}
	api.JSON(w, http.StatusOK, response)
}

func validBuildFiles(files []BuildFile) bool {
	if len(files) < 1 || len(files) > maxBuildFiles {
		return false
	}
	names := make(map[string]bool, len(files))
	size := 0
	for _, file := range files {
		key, ok := validDraftPath(file.Path)
		if !ok || names[key] || strings.ContainsRune(file.Content, 0) {
			return false
		}
		if !ragAllowedFile(path.Base(file.Path)) {
			return false
		}
		switch file.Action {
		case "upsert":
		case "delete":
			if file.Content != "" {
				return false
			}
		default:
			return false
		}
		names[key] = true
		size += len(file.Path) + len(file.Content)
	}
	if size > maxBuildContent {
		return false
	}
	for name := range names {
		for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
			if names[parent] {
				return false
			}
		}
	}
	return true
}

func readExistingBuildFile(root *os.Root, rel string) (string, bool) {
	info, err := root.Lstat(rel)
	if err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	if info.Size() > maxBuildContent {
		return "", true
	}
	file, err := root.Open(rel)
	if err != nil {
		return "", true
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxBuildContent+1))
	if err != nil || len(data) > maxBuildContent || bytes.IndexByte(data, 0) >= 0 {
		return "", true
	}
	return string(data), true
}

func writeProjectBuildFile(root *os.Root, rel, content string) error {
	if dir := path.Dir(rel); dir != "." {
		parts := strings.Split(dir, "/")
		current := ""
		for _, part := range parts {
			if current == "" {
				current = part
			} else {
				current += "/" + part
			}
			if err := root.Mkdir(current, 0770); err != nil && !errors.Is(err, os.ErrExist) {
				return err
			}
			if dirFile, err := root.Open(current); err == nil {
				_ = dirFile.Chmod(0770)
				_ = dirFile.Close()
			}
		}
	}
	file, err := root.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0660)
	if err != nil {
		return err
	}
	_, writeErr := io.WriteString(file, content)
	return errors.Join(writeErr, file.Chmod(0660), file.Close())
}
