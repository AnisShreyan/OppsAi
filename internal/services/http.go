package services

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"

	"github.com/AnisShreyan/OppsAi/internal/agent"
	"github.com/AnisShreyan/OppsAi/internal/platform"
	"github.com/go-chi/chi/v5"
)

type Handler struct {
	manager platform.ServiceManager
	audit   func(*http.Request, string, string, string)
}

func New(manager platform.ServiceManager, audit func(*http.Request, string, string, string)) *Handler {
	return &Handler{manager: manager, audit: audit}
}

func (h *Handler) Routes(router chi.Router) {
	router.Get("/services", h.list)
	router.Get("/services/{name}/logs", h.logs)
	router.Post("/services/{name}/actions", h.change)
}

func (h *Handler) List(ctx context.Context) ([]platform.Service, error) {
	services, err := h.manager.List(ctx)
	if services == nil && err == nil {
		services = []platform.Service{}
	}
	return services, err
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	result, err := h.List(r.Context())
	if err != nil {
		writeFailure(w, err)
		return
	}
	write(w, http.StatusOK, result)
}

func (h *Handler) logs(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	result, err := h.manager.Logs(r.Context(), name)
	if err != nil {
		writeFailure(w, err)
		return
	}
	write(w, http.StatusOK, map[string]string{"logs": RedactLogs(result)})
}

func (h *Handler) change(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	var input struct {
		Action string `json:"action"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF {
		write(w, http.StatusBadRequest, map[string]string{"error": "invalid service action request"})
		return
	}
	switch input.Action {
	case "start", "stop", "restart", "enable", "disable":
	default:
		write(w, http.StatusBadRequest, map[string]string{"error": "unsupported service action"})
		return
	}
	err := h.manager.Change(r.Context(), name, input.Action)
	if h.audit != nil {
		outcome := "success"
		if err != nil {
			outcome = "failed"
		}
		h.audit(r, "services."+input.Action, name, outcome)
	}
	if err != nil {
		writeFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func writeFailure(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, agent.ErrUnavailable):
		write(w, http.StatusServiceUnavailable, map[string]string{"error": "Linux service management is unavailable"})
	case errors.Is(err, agent.ErrForbidden):
		write(w, http.StatusForbidden, map[string]string{"error": "service is outside the Linux management allowlist"})
	default:
		write(w, http.StatusBadGateway, map[string]string{"error": "Linux service operation failed"})
	}
}

func write(w http.ResponseWriter, code int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(body)
}

var logSecrets = []*regexp.Regexp{
	regexp.MustCompile(`(?is)-----BEGIN [A-Z ]{0,40}PRIVATE KEY-----.*?(?:-----END [A-Z ]{0,40}PRIVATE KEY-----|\z)`),
	regexp.MustCompile(`(?i)(?:bearer|basic)\s+[a-z0-9_+./=-]{8,}`),
	regexp.MustCompile(`(?i)(?:password|passwd|secret|api[_-]?key|access[_-]?token|refresh[_-]?token)["']?\s*[:=]\s*(?:"[^"]*"|'[^']*'|[^\s,;]+)`),
	regexp.MustCompile(`\b(?:sk-[A-Za-z0-9_-]{16,}|eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+)\b`),
	regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^/@\s]+:[^/@\s]+@`),
}

// RedactLogs removes common credential formats from service log evidence.
func RedactLogs(logs string) string {
	for _, pattern := range logSecrets {
		logs = pattern.ReplaceAllString(logs, "[redacted]")
	}
	return logs
}
