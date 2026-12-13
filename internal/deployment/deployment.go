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
	"github.com/go-chi/chi/v5"
)

var (
	projectIDPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)
	projectPath      = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)
	domainLabel      = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)
	releasePattern   = regexp.MustCompile(`^[A-Z2-7]{26}$`)
	errUnavailable   = errors.New("static deployments require a distinct configured HTTPS hostname on Linux")
	errNotStatic     = errors.New("only registered static projects can be deployed")
	errInvalidSource = errors.New("static project needs an index.html and a bounded tree of ordinary files without links")
	errBusy          = errors.New("another deployment or rollback is in progress")
	errNoRollback    = errors.New("no previous release is available")
)

type Handler struct {
	DB        *sql.DB
	Workspace string
	StateDir  string
	Origin    string
	Audit     audit.Store
}

type state struct {
	Active   string `json:"active"`
	Previous string `json:"previous"`
}

type result struct {
	state
	URL string `json:"url"`
}

func staticOriginURL(origin string) (*url.URL, error) {
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil ||
		parsed.Path != "" || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" ||
		strings.Contains(origin, "#") || !dnsHostname(parsed.Hostname()) || !strings.Contains(parsed.Hostname(), ".") {
		return nil, errUnavailable
	}
	if strings.Contains(parsed.Host, ":") {
		port, err := strconv.Atoi(parsed.Port())
		if err != nil || port < 1 || port > 65535 {
			return nil, errUnavailable
		}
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
	if (net.ParseIP(dashboardHost) == nil && !dnsHostname(dashboardHost)) ||
		strings.EqualFold(dashboardHost, origin.Hostname()) || !filepath.IsAbs(h.StateDir) {
		return errUnavailable
	}
	info, err := os.Lstat(h.StateDir)
	if err != nil || !info.IsDir() || !privateDirectory(info) {
		return errors.New("static deployment state requires a private dashboard-owned directory")
	}
	return nil
}

func (h Handler) Routes(router chi.Router) {
	router.Get("/projects/{id}/deployment", h.get)
	router.Post("/projects/{id}/deployment", h.change)
}

func (h Handler) registeredProject(r *http.Request) (string, string, error) {
	id := chi.URLParam(r, "id")
	if !projectIDPattern.MatchString(id) {
		return "", "", sql.ErrNoRows
	}
	var folder, projectRuntime string
	err := h.DB.QueryRowContext(r.Context(), "SELECT path,runtime FROM projects WHERE id=?", id).Scan(&folder, &projectRuntime)
	if err != nil {
		return "", "", err
	}
	if projectRuntime != "static" || !projectPath.MatchString(folder) {
		return "", "", errNotStatic
	}
	return id, folder, nil
}

func (h Handler) get(w http.ResponseWriter, r *http.Request) {
	if _, err := staticOriginURL(h.Origin); err != nil {
		deploymentError(w, errUnavailable)
		return
	}
	id, _, err := h.registeredProject(r)
	if err != nil {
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
	if _, err := staticOriginURL(h.Origin); err != nil {
		deploymentError(w, errUnavailable)
		return
	}
	id, folder, err := h.registeredProject(r)
	if err != nil {
		deploymentError(w, err)
		return
	}

	var input struct{ Action string }
	if !api.Decode(w, r, &input) {
		return
	}
	if input.Action != "deploy" && input.Action != "rollback" {
		api.Error(w, http.StatusBadRequest, "expected deploy or rollback action")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	updated, err := h.operate(ctx, id, folder, input.Action)
	outcome := "success"
	if err != nil {
		outcome = "failed"
	}
	if h.Audit.DB != nil {
		h.Audit.Record(r, "deployment."+input.Action, id, outcome)
	}
	if err != nil {
		deploymentError(w, err)
		return
	}
	api.JSON(w, http.StatusOK, h.result(id, updated))
}

func (h Handler) result(id string, next state) result {
	var address string
	if next.Active != "" {
		address = h.Origin + "/p/" + id + "/"
	}
	return result{state: next, URL: address}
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
	case errors.Is(err, errNotStatic), errors.Is(err, errNoRollback), errors.Is(err, errBusy):
		api.Error(w, http.StatusConflict, err.Error())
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
