package api

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/AnisShreyan/OppsAi/implementations/go/internal/auth"
	"github.com/AnisShreyan/OppsAi/implementations/go/internal/server"
)

const sessionCookie = "opps_session"

type Options struct {
	Address   string
	DevOrigin string
	DataDir   string
	Version   string
}

type responseError struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"requestId"`
}

type app struct {
	options          Options
	db               *sql.DB
	auth             *auth.Service
	log              *slog.Logger
	setupAttempts    limiter
	loginAttempts    limiter
	passwordAttempts limiter
	inspection       chan struct{}
}

func New(options Options, db *sql.DB, ui http.Handler, log *slog.Logger) http.Handler {
	a := &app{options: options, db: db, auth: auth.New(db), log: log, inspection: make(chan struct{}, 2)}
	mux := http.NewServeMux()
	mux.Handle("/api/v1/health", route(http.MethodGet, func(w http.ResponseWriter, _ *http.Request) {
		send(w, http.StatusOK, map[string]string{"status": "ok"})
	}))
	mux.Handle("/api/v1/ready", route(http.MethodGet, a.ready))
	mux.Handle("/api/v1/version", route(http.MethodGet, func(w http.ResponseWriter, _ *http.Request) {
		send(w, http.StatusOK, map[string]string{"version": options.Version})
	}))
	mux.Handle("/api/v1/setup", route(http.MethodGet, a.setupStatus))
	mux.Handle("/api/v1/setup/validate-token", route(http.MethodPost, a.validateSetupToken))
	mux.Handle("/api/v1/setup/administrator", route(http.MethodPost, a.setup))
	mux.Handle("/api/v1/setup/complete", route(http.MethodPost, a.requirePermission(auth.FinishSetup, a.completeSetup)))
	mux.Handle("/api/v1/auth/login", route(http.MethodPost, a.login))
	mux.Handle("/api/v1/auth/logout", route(http.MethodPost, a.logout))
	mux.Handle("/api/v1/auth/password", route(http.MethodPost, a.requirePermission(auth.ChangeOwnPassword, a.changePassword)))
	mux.Handle("/api/v1/auth/session", route(http.MethodGet, a.requirePermission(auth.ReadSession, a.session)))
	mux.Handle("/api/v1/server", route(http.MethodGet, a.requirePermission(auth.ReadServer, a.server)))
	mux.Handle("/api/v1/server/processes", route(http.MethodGet, a.requirePermission(auth.ReadServer, a.processes)))
	mux.Handle("/api/v1/server/listeners", route(http.MethodGet, a.requirePermission(auth.ReadServer, a.listeners)))
	mux.Handle("/api/v1/server/services", route(http.MethodGet, a.requirePermission(auth.ReadServer, a.services)))
	mux.Handle("/api/v1/server/services/detail", route(http.MethodGet, a.requirePermission(auth.ReadServer, a.serviceDetail)))
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		failure(w, r, 404, "not_found", "Endpoint not found.")
	})
	mux.HandleFunc("/api", func(w http.ResponseWriter, r *http.Request) {
		failure(w, r, 404, "not_found", "Endpoint not found.")
	})
	mux.Handle("/", ui)
	return a.middleware(mux)
}

func route(method string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != method && !(method == http.MethodGet && r.Method == http.MethodHead) {
			w.Header().Set("Allow", method)
			failure(w, r, 405, "method_not_allowed", "Method not allowed.")
			return
		}
		next(w, r)
	}
}

func (a *app) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		id := rand.Text()
		h.Set("X-Request-ID", id)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; font-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		h.Set("Cache-Control", "no-store")
		defer func() {
			if recover() != nil {
				a.log.Error("request panicked", "request_id", id)
				failure(w, r, 500, "internal", "Unexpected server error.")
			}
		}()
		if r.Host != a.options.Address {
			failure(w, r, 403, "host_rejected", "Use the configured loopback address.")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			origin := r.Header.Get("Origin")
			if origin != "http://"+a.options.Address && (origin == "" || origin != a.options.DevOrigin) {
				failure(w, r, 403, "origin_rejected", "Request origin is not allowed.")
				return
			}
		}
		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		defer cancel()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (a *app) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), time.Second)
	defer cancel()
	var value int
	if err := a.db.QueryRowContext(ctx, "SELECT 1").Scan(&value); err != nil {
		failure(w, r, 503, "database_unavailable", "Database unavailable.")
		return
	}
	send(w, http.StatusOK, map[string]string{"status": "ready"})
}

func (a *app) setupStatus(w http.ResponseWriter, r *http.Request) {
	required, err := a.auth.SetupRequired(r.Context())
	if err != nil {
		a.internal(w, r)
		return
	}
	send(w, 200, map[string]bool{"required": required})
}

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (a *app) validateSetupToken(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Token string `json:"token"`
	}
	if !decode(w, r, &body) || !a.setupAttempts.take(w, r) {
		return
	}
	defer a.setupAttempts.done()

	err := a.auth.ValidateSetupToken(r.Context(), body.Token)
	switch {
	case errors.Is(err, auth.ErrInvalidCredentials):
		failure(w, r, 403, "invalid_setup_token", "Setup token is invalid, expired or already used.")
	case err != nil:
		a.internal(w, r)
	default:
		w.WriteHeader(204)
	}
}

func (a *app) setup(w http.ResponseWriter, r *http.Request) {
	var body struct {
		credentials
		Token string `json:"token"`
	}
	if !decode(w, r, &body) || !a.setupAttempts.take(w, r) {
		return
	}
	defer a.setupAttempts.done()
	err := a.auth.CreateAdministrator(r.Context(), body.Token, body.Username, body.Password)
	switch {
	case errors.Is(err, auth.ErrInvalidInput):
		failure(w, r, 400, "invalid_input", err.Error())
	case errors.Is(err, auth.ErrInvalidCredentials):
		failure(w, r, 403, "invalid_setup_token", "Setup token is invalid, expired or already used.")
	case err != nil:
		a.internal(w, r)
	default:
		a.log.Info("administrator created", "request_id", w.Header().Get("X-Request-ID"))
		send(w, 201, map[string]bool{"required": false})
	}
}

func (a *app) login(w http.ResponseWriter, r *http.Request) {
	var body credentials
	if !decode(w, r, &body) || !a.loginAttempts.take(w, r) {
		return
	}
	defer a.loginAttempts.done()
	token, err := a.auth.Login(r.Context(), body.Username, body.Password)
	switch {
	case errors.Is(err, auth.ErrInvalidCredentials):
		failure(w, r, 401, "invalid_credentials", "Invalid username or password.")
	case err != nil:
		a.internal(w, r)
	default:
		http.SetCookie(w, &http.Cookie{
			Name: sessionCookie, Value: token, Path: "/", MaxAge: int(auth.SessionLifetime.Seconds()),
			HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteStrictMode,
		})
		send(w, 200, map[string]string{"username": body.Username})
	}
}

func (a *app) logout(w http.ResponseWriter, r *http.Request) {
	_, err := a.authorize(r, auth.RevokeSession)
	switch {
	case err == nil:
		if err := a.auth.Logout(r.Context(), sessionToken(r)); err != nil {
			a.internal(w, r)
			return
		}
	case !errors.Is(err, auth.ErrInvalidSession):
		a.authorizationFailure(w, r, err)
		return
	}
	// Clear stale cookies even when the session no longer exists.
	clearSessionCookie(w, r)
	w.WriteHeader(204)
}

func (a *app) changePassword(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	var body struct {
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
	}
	if !decode(w, r, &body) || !a.passwordAttempts.take(w, r) {
		return
	}
	defer a.passwordAttempts.done()

	err := a.auth.ChangePassword(r.Context(), sessionToken(r), body.CurrentPassword, body.NewPassword)
	switch {
	case errors.Is(err, auth.ErrInvalidSession), errors.Is(err, auth.ErrPermissionDenied):
		a.authorizationFailure(w, r, err)
	case errors.Is(err, auth.ErrInvalidCredentials):
		failure(w, r, 403, "invalid_current_password", "Current password is incorrect.")
	case errors.Is(err, auth.ErrInvalidPassword):
		failure(w, r, 400, "invalid_password", err.Error())
	case err != nil:
		a.internal(w, r)
	default:
		clearSessionCookie(w, r)
		w.WriteHeader(204)
	}
}

func clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Path: "/", MaxAge: -1, HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteStrictMode,
	})
}

func (a *app) session(w http.ResponseWriter, _ *http.Request, principal auth.Principal) {
	send(w, 200, struct {
		Username                  string            `json:"username"`
		Role                      auth.Role         `json:"role"`
		Permissions               []auth.Permission `json:"permissions"`
		SetupComplete             bool              `json:"setupComplete"`
		DiscoverySources          []string          `json:"discoverySources"`
		AvailableDiscoverySources []string          `json:"availableDiscoverySources"`
	}{
		Username: principal.Username, Role: principal.Role, Permissions: principal.Role.Permissions(),
		SetupComplete: principal.SetupComplete, DiscoverySources: principal.DiscoverySources,
		AvailableDiscoverySources: server.AvailableDiscoverySources(),
	})
}

func (a *app) completeSetup(w http.ResponseWriter, r *http.Request, principal auth.Principal) {
	var sources []string
	if r.ContentLength != 0 {
		var body *struct {
			DiscoverySources []string `json:"discoverySources"`
		}
		if !decode(w, r, &body) {
			return
		}
		if body == nil {
			failure(w, r, 400, "invalid_json", "Expected a JSON object.")
			return
		}
		sources = body.DiscoverySources
		available := server.AvailableDiscoverySources()
		for index, source := range sources {
			if !slices.Contains(available, source) || slices.Contains(sources[:index], source) {
				failure(w, r, 400, "invalid_discovery_sources", "Choose distinct discovery sources available on this host.")
				return
			}
		}
	}
	if err := a.auth.CompleteSetup(r.Context(), sessionToken(r), principal.Role, sources); err != nil {
		a.authorizationFailure(w, r, err)
		return
	}
	w.WriteHeader(204)
}

func (a *app) server(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	if !a.acquireInspection(w, r) {
		return
	}
	defer func() { <-a.inspection }()
	info := server.Inspect(r.Context(), a.options.DataDir)
	info.ListenAddress = a.options.Address
	send(w, 200, info)
}

func (a *app) acquireInspection(w http.ResponseWriter, r *http.Request) bool {
	select {
	case a.inspection <- struct{}{}:
		return true
	default:
		w.Header().Set("Retry-After", "1")
		failure(w, r, 503, "server_busy", "Host inspection is busy. Try again shortly.")
		return false
	}
}

func (a *app) listeners(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	if !a.acquireInspection(w, r) {
		return
	}
	defer func() { <-a.inspection }()

	sockets, err := server.ListeningSockets(r.Context())
	if err != nil {
		a.log.Error("listening socket inventory unavailable", "request_id", w.Header().Get("X-Request-ID"), "error", err)
		failure(w, r, 503, "listeners_unavailable", "Listening socket information is unavailable.")
		return
	}
	send(w, 200, struct {
		Listeners []server.ListeningSocket `json:"listeners"`
	}{Listeners: sockets})
}

func (a *app) services(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	if !a.acquireInspection(w, r) {
		return
	}
	defer func() { <-a.inspection }()

	services, err := server.ServiceInventory(r.Context())
	switch {
	case errors.Is(err, server.ErrServiceDiscoveryUnsupported):
		failure(w, r, 501, "services_unsupported", "Service discovery requires a Linux host running systemd.")
	case err != nil:
		a.log.Error("systemd service inventory unavailable", "request_id", w.Header().Get("X-Request-ID"), "error", err)
		failure(w, r, 503, "services_unavailable", "The local systemd service inventory is unavailable.")
	default:
		send(w, 200, struct {
			Services []server.SystemService `json:"services"`
		}{Services: services})
	}
}

func (a *app) serviceDetail(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(query["name"]) != 1 {
		failure(w, r, 400, "invalid_service_name", "Supply one full systemd .service unit name.")
		return
	}
	if !a.acquireInspection(w, r) {
		return
	}
	defer func() { <-a.inspection }()

	detail, err := server.ServiceDetail(r.Context(), query.Get("name"))
	switch {
	case errors.Is(err, server.ErrInvalidServiceName):
		failure(w, r, 400, "invalid_service_name", "Supply one full systemd .service unit name.")
	case errors.Is(err, server.ErrServiceNotFound):
		failure(w, r, 404, "service_not_found", "The systemd service is no longer in the local inventory.")
	case errors.Is(err, server.ErrServiceDiscoveryUnsupported):
		failure(w, r, 501, "services_unsupported", "Service details require a Linux host running systemd.")
	case err != nil:
		a.log.Error("systemd service detail unavailable", "request_id", w.Header().Get("X-Request-ID"), "error", err)
		failure(w, r, 503, "services_unavailable", "The local systemd service detail is unavailable.")
	default:
		send(w, 200, detail)
	}
}

func (a *app) processes(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	afterPID := int32(-1)
	limit := server.DefaultProcessLimit
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		failure(w, r, 400, "invalid_pagination", "The pagination query is invalid.")
		return
	}
	if query.Has("afterPid") {
		pid, err := strconv.ParseInt(query.Get("afterPid"), 10, 32)
		if err != nil || pid < 0 {
			failure(w, r, 400, "invalid_pagination", "afterPid must be a nonnegative process ID.")
			return
		}
		afterPID = int32(pid)
	}
	if query.Has("limit") {
		size, err := strconv.Atoi(query.Get("limit"))
		if err != nil || size < 1 || size > server.MaxProcessLimit {
			failure(w, r, 400, "invalid_pagination", "limit must be between 1 and 200.")
			return
		}
		limit = size
	}
	if !a.acquireInspection(w, r) {
		return
	}
	defer func() { <-a.inspection }()

	processes, err := server.ProcessInventory(r.Context(), afterPID, limit)
	if err != nil {
		a.log.Error("process inventory unavailable", "request_id", w.Header().Get("X-Request-ID"), "error", err)
		failure(w, r, 503, "processes_unavailable", "Process information is unavailable.")
		return
	}
	send(w, 200, processes)
}

func sessionToken(r *http.Request) string {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return ""
	}
	return cookie.Value
}

func (a *app) requirePermission(permission auth.Permission, next func(http.ResponseWriter, *http.Request, auth.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		principal, err := a.authorize(r, permission)
		if err != nil {
			a.authorizationFailure(w, r, err)
			return
		}
		next(w, r, principal)
	}
}

func (a *app) authorize(r *http.Request, permission auth.Permission) (auth.Principal, error) {
	principal, err := a.auth.Session(r.Context(), sessionToken(r))
	if err != nil {
		return auth.Principal{}, err
	}
	if !principal.Role.Allows(permission) {
		return auth.Principal{}, auth.ErrPermissionDenied
	}
	return principal, nil
}

func (a *app) authorizationFailure(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, auth.ErrInvalidSession):
		failure(w, r, 401, "unauthenticated", "Sign in to continue.")
	case errors.Is(err, auth.ErrPermissionDenied):
		failure(w, r, 403, "permission_denied", "Your role does not allow this action.")
	default:
		a.internal(w, r)
	}
}

func (a *app) internal(w http.ResponseWriter, r *http.Request) {
	a.log.Error("request failed", "request_id", w.Header().Get("X-Request-ID"))
	failure(w, r, 500, "internal", "Unexpected server error.")
}

func decode(w http.ResponseWriter, r *http.Request, body any) bool {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		failure(w, r, 415, "invalid_content_type", "Send application/json.")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(body); err != nil {
		failure(w, r, 400, "invalid_json", "Expected a JSON object of at most 4096 bytes.")
		return false
	}
	if decoder.Decode(new(any)) != io.EOF {
		failure(w, r, 400, "invalid_json", "Expected one JSON object.")
		return false
	}
	return true
}

func send(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func failure(w http.ResponseWriter, _ *http.Request, status int, code, message string) {
	send(w, status, map[string]responseError{"error": {
		Code: code, Message: message, RequestID: w.Header().Get("X-Request-ID"),
	}})
}

type limiter struct {
	mu       sync.Mutex
	window   time.Time
	attempts int
	active   bool
}

func (l *limiter) take(w http.ResponseWriter, r *http.Request) bool {
	l.mu.Lock()
	now := time.Now()
	if now.After(l.window) {
		l.window, l.attempts = now.Add(time.Minute), 0
	}
	if l.active || l.attempts >= 8 {
		l.mu.Unlock()
		w.Header().Set("Retry-After", "60")
		failure(w, r, 429, "rate_limited", "Too many attempts. Try again in a minute.")
		return false
	}
	l.attempts++
	l.active = true
	l.mu.Unlock()
	return true
}

func (l *limiter) done() {
	l.mu.Lock()
	l.active = false
	l.mu.Unlock()
}
