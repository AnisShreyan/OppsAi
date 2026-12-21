package deployment

import (
	"context"
	"database/sql"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/AnisShreyan/OppsAi/internal/api"
	"github.com/AnisShreyan/OppsAi/internal/audit"
	"github.com/AnisShreyan/OppsAi/internal/platform"
	"github.com/go-chi/chi/v5"
)

var (
	projectIDPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)
	projectPath      = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)
	domainLabel      = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)
	releasePattern   = regexp.MustCompile(`^[A-Z2-7]{26}$`)
	errUnavailable   = errors.New("static deployments require a distinct configured HTTPS hostname on Linux")
	errInvalidSource = errors.New("static project needs an index.html and a bounded tree of ordinary files without links")
	errBusy          = errors.New("another deployment or rollback is in progress")
	errNoRollback    = errors.New("no previous release is available")
)

type Handler struct {
	DB                *sql.DB
	Workspace         string
	StateDir          string
	Origin            string
	SharedOrigin      bool
	Audit             audit.Store
	Workloads         platform.WorkloadManager
	ExcludedListeners []string
	operations        *operations
}

type state struct {
	Active   string `json:"active"`
	Previous string `json:"previous"`
}

type result struct {
	state
	URL        string `json:"url"`
	PreviewURL string `json:"previewUrl,omitempty"`
}

func staticOriginURL(origin string) (*url.URL, error) {
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil ||
		parsed.Path != "" || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" ||
		strings.Contains(origin, "#") {
		return nil, errUnavailable
	}
	if strings.Contains(parsed.Host, ":") {
		port, err := strconv.Atoi(parsed.Port())
		if err != nil || port < 1 || port > 65535 {
			return nil, errUnavailable
		}
	}
	switch parsed.Scheme {
	case "https":
		if !dnsHostname(parsed.Hostname()) || !strings.Contains(parsed.Hostname(), ".") {
			return nil, errUnavailable
		}
	case "http":
		host := parsed.Hostname()
		ip := net.ParseIP(host)
		isLoopback := strings.EqualFold(host, "localhost") || (ip != nil && ip.IsLoopback() && ip.String() == host)
		if !isLoopback || parsed.Port() == "" {
			return nil, errUnavailable
		}
	default:
		return nil, errUnavailable
	}
	return parsed, nil
}

// Only named DNS hosts are supported for public static sites. This excludes
// legacy numeric address spellings that browsers normalize to an IP address.
func dnsHostname(name string) bool {
	if len(name) == 0 || len(name) > 253 {
		return false
	}
	labels := strings.Split(name, ".")
	for _, label := range labels {
		if !domainLabel.MatchString(label) {
			return false
		}
	}
	suffix := strings.ToLower(labels[len(labels)-1])
	return suffix[0] >= 'a' && suffix[0] <= 'z'
}

// Validate ensures that the dashboard and static files use different hostnames,
// even when served on different ports.
func (h Handler) Validate(dashboardOrigin string) error {
	origin, err := staticOriginURL(h.Origin)
	if err != nil || runtime.GOOS != "linux" {
		return errUnavailable
	}
	dashboard, err := url.Parse(dashboardOrigin)
	if err != nil {
		return errUnavailable
	}
	dashboardHost := strings.TrimSuffix(dashboard.Hostname(), ".")
	if net.ParseIP(dashboardHost) == nil && !dnsHostname(dashboardHost) {
		return errUnavailable
	}
	if origin.Scheme == "https" && strings.EqualFold(dashboardHost, origin.Hostname()) && !(h.SharedOrigin && h.Origin == dashboardOrigin) {
		return errUnavailable
	}
	if origin.Scheme == "http" && strings.EqualFold(dashboard.Host, origin.Host) {
		return errUnavailable
	}
	return h.validateSnapshotState()
}

func (h Handler) validateSnapshotState() error {
	if runtime.GOOS != "linux" || !filepath.IsAbs(h.StateDir) {
		return errUnavailable
	}
	info, err := os.Lstat(h.StateDir)
	if err != nil || !info.IsDir() || !privateDirectory(info) {
		return errors.New("static deployment state requires a private dashboard-owned directory")
	}
	return nil
}

func (h *Handler) Init() {
	if h.operations == nil {
		h.operations = &operations{}
	}
}

func (h Handler) Routes(router chi.Router) {
	if h.operations == nil {
		h.operations = &operations{}
	}
	router.Get("/projects/{id}/deployment", h.get)
	router.Get("/projects/{id}/deployment/preview/*", h.preview)
	router.Head("/projects/{id}/deployment/preview/*", h.preview)
	router.Post("/projects/{id}/deployment", h.change)
	router.Post("/projects/{id}/deployment/cancel", h.cancelOperation)
	router.Get("/projects/{id}/deployment/logs", h.workloadLogs)
	router.Get("/projects/{id}/configuration", h.configuration)
	router.Put("/projects/{id}/configuration", h.configuration)
	router.Get("/projects/{id}/environment", h.environment)
	router.Patch("/projects/{id}/environment", h.environment)
}

func (h Handler) get(w http.ResponseWriter, r *http.Request) {
	id, _, runtime, err := h.lookupProject(r)
	if err != nil {
		deploymentError(w, err)
		return
	}
	if runtime != "static" {
		h.workload(w, r, id, "", runtime, "status")
		return
	}
	if err := h.validateSnapshotState(); err != nil {
		deploymentError(w, err)
		return
	}
	current, err := loadState(h.projectDirectory(id))
	if err != nil {
		deploymentError(w, err)
		return
	}
	api.JSON(w, http.StatusOK, h.result(id, current))
}

func (h Handler) change(w http.ResponseWriter, r *http.Request) {
	id, folder, runtime, err := h.lookupProject(r)
	if err != nil {
		deploymentError(w, err)
		return
	}
	var input struct{ Action string }
	if !api.Decode(w, r, &input) {
		return
	}
	switch input.Action {
	case "deploy", "rollback":
	case "start", "stop", "restart":
		if runtime == "static" {
			api.Error(w, http.StatusBadRequest, "static snapshots support deploy and rollback")
			return
		}
	default:
		api.Error(w, http.StatusBadRequest, "expected deploy, rollback, start, stop or restart")
		return
	}
	if runtime != "static" {
		h.workload(w, r, id, folder, runtime, input.Action)
		return
	}
	if err := h.validateSnapshotState(); err != nil {
		deploymentError(w, err)
		return
	}
	operation, finish, ok := h.operations.begin(r.Context(), id)
	if !ok {
		deploymentError(w, errBusy)
		return
	}
	defer finish()
	ctx, cancel := context.WithTimeout(operation, 30*time.Second)
	defer cancel()
	updated, err := h.operate(ctx, id, folder, input.Action)
	outcome := "success"
	if errors.Is(err, context.Canceled) {
		outcome = "canceled"
	} else if err != nil {
		outcome = "failed"
	}
	h.record(r, "deployment."+input.Action, id, outcome)
	if err != nil {
		deploymentError(w, err)
		return
	}
	api.JSON(w, http.StatusOK, h.result(id, updated))
}

func (h Handler) result(id string, next state) result {
	response := result{state: next}
	if next.Active != "" {
		response.PreviewURL = "/api/projects/" + id + "/deployment/preview/"
		if h.Origin != "" {
			response.URL = h.Origin + "/p/" + id + "/"
		}
	}
	return response
}

func (h Handler) workloadLiveURL(id string, port int) string {
	if port <= 0 {
		return ""
	}
	if origin, err := staticOriginURL(h.Origin); err == nil {
		if origin.Scheme == "http" && strings.EqualFold(origin.Hostname(), "localhost") {
			return origin.Scheme + "://" + strings.ToLower(id) + "." + origin.Host + "/"
		}
		return h.Origin + "/p/" + id + "/"
	}
	return ""
}

func (h Handler) projectDirectory(id string) string {
	return filepath.Join(h.StateDir, "deployments", id)
}

func deploymentError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		api.Error(w, http.StatusNotFound, "project not found")
	case errors.Is(err, errUnavailable):
		api.Error(w, http.StatusServiceUnavailable, err.Error())
	case errors.Is(err, errNoRollback), errors.Is(err, errBusy):
		api.Error(w, http.StatusConflict, err.Error())
	case errors.Is(err, context.Canceled):
		api.Error(w, http.StatusConflict, "project operation canceled")
	case errors.Is(err, errInvalidSource), errors.Is(err, context.DeadlineExceeded):
		api.Error(w, http.StatusUnprocessableEntity, "could not build the static release within its file or time limits")
	default:
		api.Error(w, http.StatusInternalServerError, "static deployment failed")
	}
}

func allowedName(name string) bool {
	if name == "" || strings.HasPrefix(name, ".") || len(name) > 255 ||
		strings.ContainsAny(name, "/\\") || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return false
	}
	switch strings.ToLower(name) {
	case "node_modules", "__pycache__", "id_rsa", "id_ed25519", "credentials.json", "secrets.json":
		return false
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".key", ".pem", ".p12", ".pfx", ".kdbx", ".sqlite", ".sqlite3":
		return false
	}
	return true
}
