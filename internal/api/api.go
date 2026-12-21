package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/AnisShreyan/OppsAi/internal/audit"
	"github.com/AnisShreyan/OppsAi/internal/auth"
	"github.com/AnisShreyan/OppsAi/internal/settings"
	"github.com/AnisShreyan/OppsAi/internal/system"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

type Options struct {
	Database *sql.DB
	Auth     *auth.Service
	Origin   string
	Version  string
	Frontend fs.FS
	Overview func(context.Context) system.Snapshot
	Register func(chi.Router)
}

type server struct {
	Options
	audit    audit.Store
	settings settings.Store
	limits   loginLimits
	streams  chan struct{}
}

type sessionKey struct{}

func New(options Options) http.Handler {
	s := &server{Options: options, audit: audit.Store{DB: options.Database}, settings: settings.Store{DB: options.Database, Version: options.Version}, streams: make(chan struct{}, 12)}
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Use(s.headers)
	r.Get("/healthz", s.health)
	r.Route("/api", func(r chi.Router) {
		r.Use(s.origin)
		r.Post("/login", s.login)
		r.Group(func(r chi.Router) {
			r.Use(s.authenticate)
			r.Get("/session", func(w http.ResponseWriter, r *http.Request) { JSON(w, http.StatusOK, current(r)) })
			r.Post("/logout", s.logout)
			r.Put("/password", s.changePassword)
			r.Put("/username", s.changeUsername)
			r.Get("/sessions", s.sessions)
			r.Delete("/sessions/{id}", s.revoke)
			r.Get("/settings", s.getSettings)
			r.Put("/settings", s.setSettings)
			r.Get("/audit", s.getAudit)
			r.Get("/overview", s.overview)
			r.Get("/overview/ws", s.overviewStream)
			if s.Register != nil {
				s.Register(r)
			}
		})
		r.NotFound(func(w http.ResponseWriter, r *http.Request) { Error(w, http.StatusNotFound, "API endpoint not found") })
		r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
			Error(w, http.StatusMethodNotAllowed, "HTTP method not allowed")
		})
	})
	r.Get("/*", s.serveFrontend)
	r.Head("/*", s.serveFrontend)
	return r
}

func JSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func Error(w http.ResponseWriter, status int, message string) {
	JSON(w, status, map[string]string{"error": message})
}

func Decode(w http.ResponseWriter, r *http.Request, target any) bool {
	return DecodeLimit(w, r, target, 32<<10)
}

func DecodeLimit(w http.ResponseWriter, r *http.Request, target any, limit int64) bool {
	if contentType := r.Header.Get("Content-Type"); contentType != "application/json" && !strings.HasPrefix(contentType, "application/json;") {
		Error(w, http.StatusUnsupportedMediaType, "expected application/json")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(target); err != nil || d.Decode(new(any)) != io.EOF {
		Error(w, http.StatusBadRequest, "invalid JSON request")
		return false
	}
	return true
}

func (s *server) headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Permissions-Policy", "camera=(), geolocation=(), microphone=()")
		h.Set("Cache-Control", "no-store")
		// SvelteKit emits hashed inline bootstrap scripts only when CSP hashes are configured.
		// The static adapter includes a document-level CSP with those hashes.
		h.Set("Content-Security-Policy", "object-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		if strings.HasPrefix(s.Origin, "https://") {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *server) origin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		upgrade := strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
		if (origin != "" && origin != s.Origin) || ((upgrade || r.Method != http.MethodGet && r.Method != http.MethodHead) && origin != s.Origin) {
			Error(w, http.StatusForbidden, "request origin is not allowed")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *server) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		session, err := s.Auth.Lookup(r)
		if errors.Is(err, auth.ErrSession) {
			Error(w, http.StatusUnauthorized, err.Error())
			return
		}
		if err != nil {
			internal(w, "session lookup", err)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !auth.CheckCSRF(session, r.Header.Get("X-CSRF-Token")) {
			Error(w, http.StatusForbidden, "invalid CSRF token")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), sessionKey{}, session)))
	})
}

func SessionID(r *http.Request) string {
	session, _ := r.Context().Value(sessionKey{}).(auth.Session)
	return session.ID
}

func current(r *http.Request) auth.Session { return r.Context().Value(sessionKey{}).(auth.Session) }

func internal(w http.ResponseWriter, action string, err error) {
	slog.Error("request failed", "action", action, "error", err)
	Error(w, http.StatusInternalServerError, "request could not be completed")
}

func (s *server) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.Database.PingContext(ctx); err != nil {
		Error(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	JSON(w, http.StatusOK, map[string]string{"status": "ok", "version": s.Version})
}

func (s *server) login(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Username string
		Password string
	}
	if !Decode(w, r, &input) {
		return
	}
	if !s.limits.allow(r.RemoteAddr, time.Now()) {
		w.Header().Set("Retry-After", "60")
		Error(w, http.StatusTooManyRequests, "too many login attempts")
		return
	}
	token, session, err := s.Auth.Login(r.Context(), input.Username, input.Password)
	switch {
	case errors.Is(err, auth.ErrCredentials):
		s.audit.Record(r, "login", "", "denied")
		Error(w, http.StatusUnauthorized, err.Error())
	case errors.Is(err, auth.ErrBusy):
		Error(w, http.StatusTooManyRequests, err.Error())
	case err != nil:
		internal(w, "login", err)
	default:
		s.audit.Record(r, "login", session.Username, "success")
		auth.SetCookie(w, token, session)
		JSON(w, http.StatusOK, session)
	}
}

func (s *server) logout(w http.ResponseWriter, r *http.Request) {
	session := current(r)
	if err := s.Auth.Revoke(r.Context(), session.ID); err != nil {
		internal(w, "logout", err)
		return
	}
	s.audit.Record(r, "logout", session.Username, "success")
	auth.ClearCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) changePassword(w http.ResponseWriter, r *http.Request) {
	var input struct {
		CurrentPassword string
		NewPassword     string
	}
	if !Decode(w, r, &input) {
		return
	}
	if err := auth.ValidatePassword(input.NewPassword); err != nil {
		Error(w, http.StatusBadRequest, err.Error())
		return
	}
	if !s.limits.allow(r.RemoteAddr, time.Now()) {
		Error(w, http.StatusTooManyRequests, "too many credential attempts")
		return
	}
	token, session, err := s.Auth.Change(r.Context(), current(r), input.CurrentPassword, input.NewPassword)
	s.finishCredentialChange(w, r, "password.change", token, session, err)
}

func (s *server) changeUsername(w http.ResponseWriter, r *http.Request) {
	var input struct{ CurrentPassword, Username string }
	if !Decode(w, r, &input) {
		return
	}
	if err := auth.ValidateUsername(input.Username); err != nil {
		Error(w, http.StatusBadRequest, err.Error())
		return
	}
	if !s.limits.allow(r.RemoteAddr, time.Now()) {
		Error(w, http.StatusTooManyRequests, "too many credential attempts")
		return
	}
	token, session, err := s.Auth.Rename(r.Context(), current(r), input.CurrentPassword, input.Username)
	s.finishCredentialChange(w, r, "username.change", token, session, err)
}

func (s *server) finishCredentialChange(w http.ResponseWriter, r *http.Request, action, token string, session auth.Session, err error) {
	switch {
	case errors.Is(err, auth.ErrCredentials):
		s.audit.Record(r, action, current(r).Username, "denied")
		Error(w, http.StatusForbidden, err.Error())
	case errors.Is(err, auth.ErrBusy):
		Error(w, http.StatusTooManyRequests, err.Error())
	case errors.Is(err, auth.ErrSession):
		Error(w, http.StatusUnauthorized, err.Error())
	case err != nil:
		internal(w, action, err)
	default:
		s.audit.Record(r, action, session.Username, "success")
		auth.SetCookie(w, token, session)
		JSON(w, http.StatusOK, session)
	}
}

func (s *server) sessions(w http.ResponseWriter, r *http.Request) {
	result, err := s.Auth.List(r.Context(), current(r).ID)
	if err != nil {
		internal(w, "session list", err)
		return
	}
	JSON(w, http.StatusOK, result)
}

func (s *server) revoke(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if len(id) < 26 || len(id) > 64 {
		Error(w, http.StatusBadRequest, "invalid session ID")
		return
	}
	if err := s.Auth.Revoke(r.Context(), id); err != nil {
		internal(w, "session revoke", err)
		return
	}
	if id == current(r).ID {
		auth.ClearCookie(w)
	}
	s.audit.Record(r, "session.revoke", "", "success")
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) getSettings(w http.ResponseWriter, r *http.Request) {
	result, err := s.settings.Read(r.Context())
	if err != nil {
		internal(w, "settings read", err)
		return
	}
	JSON(w, http.StatusOK, result)
}

func (s *server) setSettings(w http.ResponseWriter, r *http.Request) {
	var update settings.Update
	if !Decode(w, r, &update) {
		return
	}
	if err := update.Validate(); err != nil {
		Error(w, http.StatusBadRequest, err.Error())
		return
	}
	result, err := s.settings.Update(r.Context(), update)
	if err != nil {
		internal(w, "settings update", err)
		return
	}
	s.audit.Record(r, "settings.update", "", "success")
	JSON(w, http.StatusOK, result)
}

func (s *server) getAudit(w http.ResponseWriter, r *http.Request) {
	result, err := s.audit.List(r.Context())
	if err != nil {
		internal(w, "audit read", err)
		return
	}
	JSON(w, http.StatusOK, result)
}

func (s *server) overview(w http.ResponseWriter, r *http.Request) {
	JSON(w, http.StatusOK, s.Overview(r.Context()))
}

func (s *server) overviewStream(w http.ResponseWriter, r *http.Request) {
	select {
	case s.streams <- struct{}{}:
		defer func() { <-s.streams }()
	default:
		Error(w, http.StatusTooManyRequests, "too many active overview streams")
		return
	}
	origin, _ := url.Parse(s.Origin)
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: []string{origin.Host}})
	if err != nil {
		return
	}
	defer conn.CloseNow()
	ctx := conn.CloseRead(r.Context())
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		if _, err := s.Auth.Lookup(r.WithContext(ctx)); err != nil {
			_ = conn.Close(websocket.StatusPolicyViolation, "session expired or revoked")
			return
		}
		timeout, cancel := context.WithTimeout(ctx, 2*time.Second)
		err := wsjson.Write(timeout, conn, s.Overview(timeout))
		cancel()
		if err != nil {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *server) serveFrontend(w http.ResponseWriter, r *http.Request) {
	if s.Frontend == nil {
		http.Error(w, "Dashboard assets are missing. Build with the frontend tag.", http.StatusServiceUnavailable)
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/")
	if name == "" {
		name = "index.html"
	}
	if fs.ValidPath(name) {
		if stat, err := fs.Stat(s.Frontend, name); err == nil && !stat.IsDir() {
			if strings.HasPrefix(name, "_app/immutable/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			http.ServeFileFS(w, r, s.Frontend, name)
			return
		}
	}
	if path.Ext(name) != "" || strings.HasPrefix(name, "api/") {
		http.NotFound(w, r)
		return
	}
	http.ServeFileFS(w, r, s.Frontend, "index.html")
}
