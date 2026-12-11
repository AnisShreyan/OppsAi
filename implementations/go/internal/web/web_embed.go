//go:build embedui

package web

import (
	"embed"
	"io/fs"
	"net/http"
	"strings"
)

//go:embed dist
var files embed.FS

func Handler() http.Handler {
	dist, err := fs.Sub(files, "dist")
	if err != nil {
		panic(err)
	}
	static := http.FileServerFS(dist)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/", "/overview", "/setup", "/login":
			// Serve the same Vite entry point for supported client routes.
			entry := r.Clone(r.Context())
			entry.URL.Path = "/"
			static.ServeHTTP(w, entry)
		default:
			if !strings.HasPrefix(r.URL.Path, "/assets/") {
				http.NotFound(w, r)
				return
			}
			static.ServeHTTP(w, r)
		}
	})
}
