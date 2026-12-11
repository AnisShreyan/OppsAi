//go:build !embedui

package web

import "net/http"

func Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "Dashboard assets are not embedded in this build. Use make dev or make build.", http.StatusServiceUnavailable)
	})
}
