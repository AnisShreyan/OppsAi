package filesystem

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/go-chi/chi/v5"
)

const maxTransfer = int64(1 << 30)

var (
	errPath        = errors.New("invalid or protected project path")
	errUnsupported = errors.New("workspace browsing requires Linux path resolution support")
	errTooLarge    = errors.New("workspace operation exceeds its size limit")
	errType        = errors.New("only regular files and directories are supported")
)

type entry struct {
	Name       string    `json:"name"`
	Path       string    `json:"path"`
	Type       string    `json:"type"`
	Size       int64     `json:"size"`
	Mode       string    `json:"mode"`
	ModifiedAt time.Time `json:"modifiedAt"`
	UID        uint32    `json:"uid"`
	GID        uint32    `json:"gid"`
}

type operation struct {
	Action      string `json:"action"`
	Path        string `json:"path"`
	Destination string `json:"destination"`
	Mode        string `json:"mode"`
}

type workspaceView interface {
	close()
	list(string) ([]entry, error)
	read(string) (*os.File, error)
	put(string, io.Reader) error
	apply(operation) error
}

type Handler struct {
	workspace string
	audit     func(*http.Request, string, string, string)
}

func New(workspace string, audit func(*http.Request, string, string, string)) *Handler {
	return &Handler{workspace: workspace, audit: audit}
}

func (h *Handler) Routes(router chi.Router) {
	router.Get("/files", h.list)
	router.Get("/files/content", h.get)
	router.Put("/files/content", h.put)
	router.Post("/files/operations", h.operate)
}

func protectedName(name string) bool {
	name = strings.ToLower(name)
	switch name {
	case ".env", ".git", ".ssh", ".aws", ".gnupg", ".kube", ".npmrc", ".pypirc", ".netrc", ".git-credentials", ".docker", ".codex", ".oppsai":
		return true
	}
	switch path.Ext(name) {
	case ".key", ".pem", ".p12", ".pfx":
		return true
	}
	return strings.HasPrefix(name, ".env.") || strings.HasPrefix(name, ".oppsai-write-")
}

func safePath(name string, rootOK bool) bool {
	if name == "." {
		return rootOK
	}
	if name == "" || len(name) > 4096 || name[0] == '/' || name == ".." || path.Clean(name) != name ||
		strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if part == ".." || len(part) > 255 || protectedName(part) {
			return false
		}
	}
	return true
}

func permission(mode string) (os.FileMode, error) {
	if len(mode) < 3 || len(mode) > 4 {
		return 0, errPath
	}
	parsed, err := strconv.ParseUint(mode, 8, 9)
	if err != nil || parsed&0002 != 0 {
		return 0, errPath
	}
	return os.FileMode(parsed), nil
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("path")
	if name == "" {
		name = "."
	}
	if !safePath(name, true) {
		fail(w, errPath)
		return
	}
	view, err := openWorkspace(h.workspace)
	if err != nil {
		fail(w, err)
		return
	}
	defer view.close()
	entries, err := view.list(name)
	if err != nil {
		fail(w, err)
		return
	}
	write(w, http.StatusOK, entries)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("path")
	if !safePath(name, false) {
		fail(w, errPath)
		return
	}
	view, err := openWorkspace(h.workspace)
	if err != nil {
		fail(w, err)
		return
	}
	defer view.close()
	file, err := view.read(name)
	if err != nil {
		fail(w, err)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Security-Policy", "sandbox")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(name)}))
	}
	http.ServeContent(w, r, path.Base(name), info.ModTime(), file)
}

func (h *Handler) put(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("path")
	if !safePath(name, false) {
		fail(w, errPath)
		return
	}
	if r.ContentLength > maxTransfer {
		fail(w, errTooLarge)
		return
	}
	view, err := openWorkspace(h.workspace)
	if err != nil {
		fail(w, err)
		return
	}
	defer view.close()
	err = view.put(name, http.MaxBytesReader(w, r.Body, maxTransfer))
	h.record(r, "write", name, err)
	if err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) operate(w http.ResponseWriter, r *http.Request) {
	var spec operation
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&spec) != nil || decoder.Decode(new(any)) != io.EOF || !safePath(spec.Path, false) {
		fail(w, errPath)
		return
	}
	switch spec.Action {
	case "mkdir", "create", "delete":
		if spec.Mode != "" || spec.Destination != "" {
			fail(w, errPath)
			return
		}
	case "move", "rename", "copy":
		if spec.Mode != "" || !safePath(spec.Destination, false) || spec.Path == spec.Destination {
			fail(w, errPath)
			return
		}
	case "chmod":
		if _, err := permission(spec.Mode); err != nil || spec.Destination != "" {
			fail(w, errPath)
			return
		}
	default:
		write(w, http.StatusNotImplemented, map[string]string{"error": "this file operation is unavailable"})
		return
	}
	view, err := openWorkspace(h.workspace)
	if err != nil {
		fail(w, err)
		return
	}
	defer view.close()
	err = view.apply(spec)
	target := spec.Path
	if spec.Destination != "" {
		target += " → " + spec.Destination
	}
	h.record(r, spec.Action, target, err)
	if err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) record(r *http.Request, action, target string, err error) {
	if h.audit == nil {
		return
	}
	outcome := "success"
	if err != nil {
		outcome = "failed"
	}
	h.audit(r, "files."+action, target, outcome)
}

func fail(w http.ResponseWriter, err error) {
	status, message := statusFor(err)
	write(w, status, map[string]string{"error": message})
}

func statusFor(err error) (int, string) {
	var oversized *http.MaxBytesError
	switch {
	case errors.Is(err, errPath):
		return http.StatusBadRequest, errPath.Error()
	case errors.Is(err, errType), errors.Is(err, os.ErrPermission):
		return http.StatusForbidden, "file type or access is restricted"
	case errors.Is(err, os.ErrNotExist):
		return http.StatusNotFound, "workspace path does not exist"
	case errors.Is(err, os.ErrExist):
		return http.StatusConflict, "destination already exists"
	case errors.Is(err, errUnsupported):
		return http.StatusNotImplemented, errUnsupported.Error()
	case errors.Is(err, errTooLarge), errors.As(err, &oversized):
		return http.StatusRequestEntityTooLarge, errTooLarge.Error()
	default:
		return platformStatus(err)
	}
}

func write(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
