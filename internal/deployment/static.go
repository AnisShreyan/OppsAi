package deployment

import (
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Static is the asset-only handler for a separate listener.
// Its configured external Host is required, including a port when configured.
func (h Handler) Static(dashboardOrigin string) http.Handler {
	if err := h.Validate(dashboardOrigin); err != nil {
		return http.NotFoundHandler()
	}
	origin, configErr := staticOriginURL(h.Origin)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if configErr != nil || !strings.EqualFold(r.Host, origin.Host) ||
			!strings.HasPrefix(r.URL.Path, "/p/") || encodedSeparator(r.URL.RawPath) {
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
	})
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
