package deployment

import (
	"context"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/AnisShreyan/OppsAi/internal/platform"
)

// Static is the public/local project listener handler for static snapshots
// and, on loopback localhost origins, <project-id>.localhost subdomain routing.
func (h Handler) Static(dashboardOrigin string) http.Handler {
	if err := h.Validate(dashboardOrigin); err != nil {
		return http.NotFoundHandler()
	}
	origin, configErr := staticOriginURL(h.Origin)
	allowSubdomain := configErr == nil && origin.Scheme == "http" && strings.EqualFold(origin.Hostname(), "localhost")
	subdomainSuffix := "." + strings.ToLower(origin.Host)
	transport := newWorkloadProxyTransport()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if configErr != nil || encodedSeparator(r.URL.RawPath) {
			http.NotFound(w, r)
			return
		}
		if strings.EqualFold(r.Host, origin.Host) {
			if !strings.HasPrefix(r.URL.Path, "/p/") {
				http.NotFound(w, r)
				return
			}
			relative := strings.TrimPrefix(r.URL.Path, "/p/")
			id, name, hasSlash := strings.Cut(relative, "/")
			if !projectIDPattern.MatchString(id) {
				http.NotFound(w, r)
				return
			}
			h.serveStatic(w, r, id, name, hasSlash)
			return
		}
		if allowSubdomain && strings.HasSuffix(strings.ToLower(r.Host), subdomainSuffix) {
			rawID := r.Host[:len(r.Host)-len(subdomainSuffix)]
			if projectIDPattern.MatchString(rawID) {
				h.serveSubdomainProject(w, r, rawID, transport)
				return
			}
		}
		http.NotFound(w, r)
	})
}

func (h Handler) serveSubdomainProject(w http.ResponseWriter, r *http.Request, rawID string, transport *http.Transport) {
	if h.DB == nil {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	var id, runtime string
	if err := h.DB.QueryRowContext(ctx, "SELECT id, runtime FROM projects WHERE lower(id)=?", strings.ToLower(rawID)).Scan(&id, &runtime); err != nil {
		http.NotFound(w, r)
		return
	}
	if runtime == "static" {
		h.serveStatic(w, r, id, strings.TrimPrefix(r.URL.Path, "/"), true)
		return
	}
	if h.Workloads == nil {
		http.Error(w, "project unavailable", http.StatusServiceUnavailable)
		return
	}
	result, err := h.Workloads.Workload(ctx, platform.WorkloadRequest{Action: "endpoint", ID: id})
	if err != nil || !allowedWorkloadPort(result.Port, result.Running, h.ExcludedListeners) {
		http.Error(w, "project unavailable", http.StatusServiceUnavailable)
		return
	}
	serveWorkloadReverseProxy(w, r, transport, result.Port, "http")
}

func (h Handler) serveStatic(w http.ResponseWriter, r *http.Request, id, name string, hasSlash bool) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	current, err := loadState(h.projectDirectory(id))
	if err != nil || current.Active == "" {
		http.NotFound(w, r)
		return
	}
	if !hasSlash {
		redirectDirectory(w, r)
		return
	}
	if strings.HasPrefix(name, "/") || strings.Contains(name, "//") {
		http.NotFound(w, r)
		return
	}
	name = strings.TrimSuffix(name, "/")
	if name != "" {
		for _, part := range strings.Split(name, "/") {
			if !allowedName(part) {
				http.NotFound(w, r)
				return
			}
		}
	}

	release, err := os.OpenRoot(filepath.Join(h.projectDirectory(id), "releases", current.Active))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer release.Close()
	if name == "" {
		name = "."
	}
	info, err := release.Lstat(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if info.IsDir() {
		if !strings.HasSuffix(r.URL.Path, "/") {
			redirectDirectory(w, r)
			return
		}
		name = path.Join(name, "index.html")
		info, err = release.Lstat(name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
	}
	if !info.Mode().IsRegular() || (strings.HasSuffix(r.URL.Path, "/") && path.Base(name) != "index.html") {
		http.NotFound(w, r)
		return
	}
	file, err := release.Open(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()

	headers := w.Header()
	headers.Set("Content-Security-Policy", "frame-ancestors 'none'; object-src 'none'; base-uri 'self'")
	headers.Set("Referrer-Policy", "no-referrer")
	headers.Set("X-Content-Type-Options", "nosniff")
	headers.Set("Cache-Control", "no-store")
	contentType := mime.TypeByExtension(filepath.Ext(name))
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	headers.Set("Content-Type", contentType)
	http.ServeContent(w, r, info.Name(), info.ModTime(), file)
}

func encodedSeparator(raw string) bool {
	raw = strings.ToLower(raw)
	return strings.Contains(raw, "%2f") || strings.Contains(raw, "%5c")
}

func redirectDirectory(w http.ResponseWriter, r *http.Request) {
	target := url.URL{Path: r.URL.Path + "/", RawQuery: r.URL.RawQuery}
	http.Redirect(w, r, target.String(), http.StatusPermanentRedirect)
}
