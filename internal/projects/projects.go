package projects

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/AnisShreyan/OppsAi/internal/api"
	"github.com/AnisShreyan/OppsAi/internal/audit"
	"github.com/AnisShreyan/OppsAi/internal/platform"
	"github.com/go-chi/chi/v5"
)

const discoveryLimit = 512

var projectPath = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)
var pathConflict = errors.New("project path already exists")

type Project struct {
	ID               string     `json:"id,omitempty"`
	Name             string     `json:"name"`
	Path             string     `json:"path"`
	Runtime          string     `json:"runtime"`
	CreatedAt        *time.Time `json:"createdAt,omitempty"`
	LiveURL          string     `json:"liveUrl,omitempty"`
	DeployError      string     `json:"deployError,omitempty"`
	DeploymentQueued bool       `json:"deploymentQueued,omitempty"`
}

type Handler struct {
	EmbeddingAddress, EmbeddingModel string
	DB                               *sql.DB
	Workspace                        string
	PrivateDir                       string
	DeployEnabled                    bool
	WorkloadsAvailable               func(context.Context) bool
	DomainsAvailable                 func(context.Context) bool
	Audit                            audit.Store
	Generate                         draftGenerator
	Build                            projectBuilder
	QueueDeploy                      func(context.Context, string) error
	AIConnected                      func() bool
	Inventory                        func(context.Context) ([]platform.InventoryItem, error)
}

func (h Handler) Routes(router chi.Router) {
	router.Get("/projects", h.list)
	router.Get("/projects/discover", h.discover)
	router.Get("/projects/inventory", h.inventory)
	router.Post("/projects/draft", h.generateDraft)
	router.Post("/projects/draft/save", h.saveDraft)
	router.Get("/projects/capabilities", func(w http.ResponseWriter, r *http.Request) {
		api.JSON(w, http.StatusOK, map[string]bool{
			"empty": true, "import": true, "clone": h.canClone(), "deploy": h.DeployEnabled,
			"ai":             h.canDraft(),
			"build":          h.canBuild(),
			"deploymentJobs": h.QueueDeploy != nil,
			"workloads":      h.WorkloadsAvailable != nil && h.WorkloadsAvailable(r.Context()),
			"domains":        h.DomainsAvailable != nil && h.DomainsAvailable(r.Context()),
		})
	})
	router.Post("/projects", h.create)
	router.Get("/projects/{id}", h.get)
	router.Get("/projects/{id}/rag", h.rag)
	router.Post("/projects/{id}/build", h.buildProject)
	router.Post("/projects/{id}/build/apply", h.applyBuild)
}

func (h Handler) record(r *http.Request, action, target, outcome string) {
	if h.Audit.DB != nil {
		h.Audit.Record(r, action, target, outcome)
	}
}

func (h Handler) Count(ctx context.Context) *int {
	var count int
	if err := h.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM projects").Scan(&count); err != nil {
		return nil
	}
	return &count
}

func scan(row interface{ Scan(...any) error }) (Project, error) {
	var project Project
	var created int64
	if err := row.Scan(&project.ID, &project.Name, &project.Path, &project.Runtime, &created); err != nil {
		return project, err
	}
	timestamp := time.Unix(created, 0).UTC()
	project.CreatedAt = &timestamp
	return project, nil
}

func (h Handler) list(w http.ResponseWriter, r *http.Request) {
	rows, err := h.DB.QueryContext(r.Context(), "SELECT id,name,path,runtime,created_at FROM projects ORDER BY name,id")
	if err != nil {
		api.Error(w, http.StatusInternalServerError, "could not list projects")
		return
	}
	defer rows.Close()
	projects := []Project{}
	for rows.Next() {
		project, err := scan(rows)
		if err != nil {
			api.Error(w, http.StatusInternalServerError, "could not read project")
			return
		}
		projects = append(projects, project)
	}
	if err := rows.Err(); err != nil {
		api.Error(w, http.StatusInternalServerError, "could not list projects")
		return
	}
	api.JSON(w, http.StatusOK, projects)
}

func (h Handler) get(w http.ResponseWriter, r *http.Request) {
	project, err := scan(h.DB.QueryRowContext(r.Context(), "SELECT id,name,path,runtime,created_at FROM projects WHERE id=?", chi.URLParam(r, "id")))
	if errors.Is(err, sql.ErrNoRows) {
		api.Error(w, http.StatusNotFound, "project not found")
		return
	}
	if err != nil {
		api.Error(w, http.StatusInternalServerError, "could not read project")
		return
	}
	api.JSON(w, http.StatusOK, project)
}

func (h Handler) discover(w http.ResponseWriter, r *http.Request) {
	root, err := os.OpenRoot(h.Workspace)
	if err != nil {
		api.Error(w, http.StatusServiceUnavailable, "project workspace unavailable")
		return
	}
	defer root.Close()
	directory, err := root.Open(".")
	if err != nil {
		api.Error(w, http.StatusServiceUnavailable, "project workspace unreadable")
		return
	}
	defer directory.Close()
	entries, err := directory.ReadDir(discoveryLimit)
	if err != nil && !errors.Is(err, io.EOF) {
		api.Error(w, http.StatusInternalServerError, "could not scan workspace")
		return
	}
	projects := []Project{}
	for _, entry := range entries {
		if !entry.IsDir() || !projectPath.MatchString(entry.Name()) {
			continue
		}
		subdir, err := root.OpenRoot(entry.Name())
		if err != nil {
			continue
		}
		runtime := detectRuntime(subdir)
		_ = subdir.Close()
		projects = append(projects, Project{Name: entry.Name(), Path: entry.Name(), Runtime: runtime})
	}
	api.JSON(w, http.StatusOK, projects)
}

func detectRuntime(root *os.Root) string {
	markers := []struct{ file, runtime string }{
		{platform.StackManifestName, "stack"}, {"compose.yaml", "compose"}, {"compose.yml", "compose"}, {"docker-compose.yml", "compose"}, {"docker-compose.yaml", "compose"}, {"Dockerfile", "docker"},
		{"package.json", "node"}, {"go.mod", "go"}, {"pyproject.toml", "python"}, {"requirements.txt", "python"}, {"Pipfile", "python"}, {"app.py", "python"},
		{"Cargo.toml", "rust"}, {"composer.json", "php"}, {"index.php", "php"}, {"index.html", "static"},
	}
	for _, marker := range markers {
		if info, err := root.Lstat(marker.file); err == nil && info.Mode().IsRegular() {
			return marker.runtime
		}
	}
	return "unknown"
}

func (h Handler) create(w http.ResponseWriter, r *http.Request) {
	var input struct{ Name, Path, Method, Repository string }
	if !api.Decode(w, r, &input) {
		return
	}
	if input.Method == "upload" || input.Method == "ai" {
		api.Error(w, http.StatusNotImplemented, "this project creation method is disabled in this alpha")
		return
	}
	if input.Method != "import" && input.Method != "empty" && input.Method != "clone" {
		api.Error(w, http.StatusBadRequest, "expected clone, import or empty method")
		return
	}
	input.Name = strings.TrimSpace(input.Name)
	if !validProjectIdentity(input.Name, input.Path) {
		api.Error(w, http.StatusBadRequest, "enter a name and a single workspace folder name")
		return
	}
	var project Project
	var err error
	if input.Method == "clone" {
		project, err = h.clone(r.Context(), input.Name, input.Path, input.Repository)
	} else {
		project, err = h.add(r.Context(), input.Name, input.Path, input.Method == "empty")
	}
	switch {
	case errors.Is(err, pathConflict):
		h.Audit.Record(r, "project."+input.Method, input.Path, "conflict")
		api.Error(w, http.StatusConflict, err.Error())
	case errors.Is(err, errRepository):
		h.Audit.Record(r, "project.clone", input.Path, "denied")
		api.Error(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, errCloneUnavailable):
		api.Error(w, http.StatusServiceUnavailable, err.Error())
	case errors.Is(err, errCloneBusy):
		api.Error(w, http.StatusTooManyRequests, err.Error())
	case errors.Is(err, errCloneFailed), errors.Is(err, errUnregistered):
		h.Audit.Record(r, "project.clone", input.Path, "failed")
		api.Error(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, os.ErrNotExist):
		api.Error(w, http.StatusNotFound, "workspace or project folder not found")
	case err != nil:
		h.Audit.Record(r, "project."+input.Method, input.Path, "failed")
		api.Error(w, http.StatusUnprocessableEntity, "project folder is unavailable")
	default:
		h.Audit.Record(r, "project."+input.Method, input.Path, "success")
		api.JSON(w, http.StatusCreated, project)
	}
}

func validProjectIdentity(name, path string) bool {
	return projectPath.MatchString(path) && name != "" && len(name) <= 100 && !strings.ContainsAny(name, "\r\n\x00")
}

func (h Handler) add(ctx context.Context, name, path string, create bool) (Project, error) {
	root, err := os.OpenRoot(h.Workspace)
	if err != nil {
		return Project{}, err
	}
	defer root.Close()
	tx, err := h.DB.BeginTx(ctx, nil)
	if err != nil {
		return Project{}, err
	}
	defer tx.Rollback()
	var exists bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM projects WHERE path=?)", path).Scan(&exists); err != nil {
		return Project{}, err
	}
	if exists {
		return Project{}, pathConflict
	}
	if create {
		if err := createEmptyProject(root, path); err != nil {
			return Project{}, err
		}
	}
	info, err := root.Lstat(path)
	if err != nil {
		return Project{}, err
	}
	if !info.IsDir() {
		return Project{}, errors.New("expected workspace directory")
	}
	projectRoot, err := root.OpenRoot(path)
	if err != nil {
		return Project{}, err
	}
	defer projectRoot.Close()
	project, err := insertProject(ctx, tx, name, path, detectRuntime(projectRoot))
	if err != nil {
		return Project{}, err
	}
	if err := tx.Commit(); err != nil {
		return Project{}, err
	}
	return project, nil
}

func insertProject(ctx context.Context, tx *sql.Tx, name, path, runtime string) (Project, error) {
	now := time.Now().UTC().Truncate(time.Second)
	project := Project{ID: rand.Text(), Name: name, Path: path, Runtime: runtime, CreatedAt: &now}
	if _, err := tx.ExecContext(ctx, "INSERT INTO projects (id,name,path,runtime,created_at) VALUES(?,?,?,?,?)", project.ID, project.Name, project.Path, project.Runtime, now.Unix()); err != nil {
		return Project{}, err
	}
	return project, nil
}
