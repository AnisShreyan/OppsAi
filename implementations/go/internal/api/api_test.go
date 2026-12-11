package api

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/AnisShreyan/OppsAi/implementations/go/internal/auth"
	"github.com/AnisShreyan/OppsAi/implementations/go/internal/database"
)

const address = "127.0.0.1:8080"

func TestHTTPFlow(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	db, err := database.Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := New(Options{Address: address, DataDir: dir, Version: "test"}, db, http.NotFoundHandler(), log)
	request := func(method, path, body, origin string, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "http://"+address+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", origin)
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	for _, c := range []struct {
		path   string
		status int
		body   string
	}{
		{"/health", 200, `"ok"`},
		{"/ready", 200, `"ready"`},
		{"/version", 200, `"test"`},
		{"/setup", 200, `"required":true`},
		{"/auth/session", 401, `"unauthenticated"`},
		{"/server", 401, `"unauthenticated"`},
		{"/server/processes", 401, `"unauthenticated"`},
		{"/server/listeners", 401, `"unauthenticated"`},
		{"/server/services", 401, `"unauthenticated"`},
		{"/server/services/detail?name=example.service", 401, `"unauthenticated"`},
		{"/future", 404, `"not_found"`},
	} {
		t.Run(c.path, func(t *testing.T) {
			w := request("GET", "/api/v1"+c.path, "", "", nil)
			if w.Code != c.status || !strings.Contains(w.Body.String(), c.body) {
				t.Fatalf("status %d body %s", w.Code, w.Body)
			}
			id := w.Header().Get("X-Request-ID")
			if id == "" || (c.status >= 400 && !strings.Contains(w.Body.String(), id)) {
				t.Fatal("expected request ID header and matching error envelope")
			}
		})
	}

	r := httptest.NewRequest("GET", "http://example.test/api/v1/health", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("unexpected host received status %d", w.Code)
	}
	token, err := auth.New(db).IssueSetupToken(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	const credentials = `"username":"test-admin","password":"disposable-test-passphrase"`
	setup := `{"token":"` + token + `",` + credentials + `}`
	login := `{` + credentials + `}`
	origin := "http://" + address
	if w := request("POST", "/api/v1/setup/administrator", setup, "http://example.test", nil); w.Code != 403 {
		t.Fatalf("cross-origin setup returned %d", w.Code)
	}
	if w := request("POST", "/api/v1/setup/administrator", setup, origin, nil); w.Code != 201 {
		t.Fatalf("setup failed with %d: %s", w.Code, w.Body)
	}
	if w := request("POST", "/api/v1/setup/administrator", setup, origin, nil); w.Code != 403 {
		t.Fatalf("reused setup token returned %d", w.Code)
	}
	if w := request("POST", "/api/v1/auth/login", `{"username":"test-admin","password":"wrong"}`, origin, nil); w.Code != 401 {
		t.Fatalf("wrong password returned %d", w.Code)
	}
	w = request("POST", "/api/v1/auth/login", login, origin, nil)
	cookies := w.Result().Cookies()
	if w.Code != 200 || len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode || cookies[0].MaxAge <= 0 {
		t.Fatalf("login status %d or incorrect cookie flags", w.Code)
	}
	session := cookies[0]
	if w := request("POST", "/api/v1/server/listeners", "{}", origin, session); w.Code != 405 ||
		w.Header().Get("Allow") != "GET" {
		t.Fatalf("listening socket inventory accepted a write method: %d", w.Code)
	}
	if w := request("POST", "/api/v1/server/services", "{}", origin, session); w.Code != 405 ||
		w.Header().Get("Allow") != "GET" {
		t.Fatalf("service inventory accepted a write method: %d", w.Code)
	}
	const serviceDetail = "/api/v1/server/services/detail"
	if w := request("POST", serviceDetail+"?name=example.service", "{}", origin, session); w.Code != 405 || w.Header().Get("Allow") != "GET" {
		t.Fatalf("service detail accepted a write method: %d", w.Code)
	}
	for _, query := range []string{"", "name=", "name=%ZZ", "name=*.service", "name=--help", "name=%2ftmp%2fdemo.service", "name=a.service&name=b.service"} {
		w := request("GET", serviceDetail+"?"+query, "", "", session)
		if w.Code != 400 || !strings.Contains(w.Body.String(), `"invalid_service_name"`) {
			t.Fatalf("invalid service query %q returned %d: %s", query, w.Code, w.Body)
		}
	}
	for _, query := range []string{"afterPid=-1", "afterPid=2147483648", "limit=0", "limit=201", "limit=%ZZ"} {
		w := request("GET", "/api/v1/server/processes?"+query, "", "", session)
		if w.Code != 400 || !strings.Contains(w.Body.String(), `"invalid_pagination"`) {
			t.Fatalf("invalid process query %q returned %d: %s", query, w.Code, w.Body)
		}
	}
	if w := request("GET", "/api/v1/server", "", "", session); w.Code != 200 || !strings.Contains(w.Body.String(), `"architecture"`) ||
		!strings.Contains(w.Body.String(), `"loadAverages"`) || !strings.Contains(w.Body.String(), `"networkInterfaces"`) {
		t.Fatalf("authorized host read returned %d: %s", w.Code, w.Body)
	}
	if w := request("POST", "/api/v1/auth/logout", "{}", "", session); w.Code != 403 {
		t.Fatalf("logout without an origin returned %d", w.Code)
	}
	if w := request("POST", "/api/v1/auth/logout", "{}", origin, session); w.Code != 204 {
		t.Fatalf("logout returned %d", w.Code)
	}
	if w := request("GET", "/api/v1/auth/session", "", "", session); w.Code != 401 {
		t.Fatalf("revoked session returned %d", w.Code)
	}
	for range 6 {
		request("POST", "/api/v1/auth/login", "{}", origin, nil)
	}
	if w := request("POST", "/api/v1/auth/login", login, origin, nil); w.Code != 429 {
		t.Fatalf("rate-limited login returned %d", w.Code)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if w := request("GET", "/api/v1/ready", "", "", nil); w.Code != 503 {
		t.Fatalf("closed database readiness returned %d", w.Code)
	}
}

func TestPasswordChangeHTTPFlow(t *testing.T) {
	ctx := t.Context()
	const (
		username    = "test-admin"
		password    = "disposable-original-password"
		replacement = "disposable-replacement-password"
		origin      = "http://" + address
		path        = "/api/v1/auth/password"
	)
	dir := filepath.Join(t.TempDir(), "data")
	db, err := database.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	service := auth.New(db)
	setup, err := service.IssueSetupToken(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.CreateAdministrator(ctx, setup, username, password); err != nil {
		t.Fatal(err)
	}
	var tokens []string
	for range 2 {
		token, err := service.Login(ctx, username, password)
		if err != nil {
			t.Fatal(err)
		}
		tokens = append(tokens, token)
	}

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := New(Options{Address: address}, db, http.NotFoundHandler(), log)
	change := func(token, requestOrigin, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, origin+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", requestOrigin)
		if token != "" {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	const validBody = `{"currentPassword":"` + password + `","newPassword":"` + replacement + `"}`
	for _, tc := range []struct {
		name, token, requestOrigin, body, code string
		status                                 int
	}{
		{"missing session", "", origin, validBody, "unauthenticated", 401},
		{"cross origin", tokens[0], "http://example.test", validBody, "origin_rejected", 403},
		{"wrong password", tokens[0], origin, `{"currentPassword":"wrong","newPassword":"` + replacement + `"}`, "invalid_current_password", 403},
		{"short replacement", tokens[0], origin, `{"currentPassword":"` + password + `","newPassword":"short"}`, "invalid_password", 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := change(tc.token, tc.requestOrigin, tc.body)
			if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.code) || w.Header().Get("Set-Cookie") != "" {
				t.Fatalf("status %d, body %s or unexpected cookie change", w.Code, w.Body)
			}
		})
	}
	if _, err := db.ExecContext(ctx, `
		CREATE TRIGGER fail_password_change_revoke BEFORE DELETE ON sessions
		BEGIN
		  SELECT RAISE(ABORT, 'session deletion failed');
		END`); err != nil {
		t.Fatal(err)
	}
	if w := change(tokens[0], origin, validBody); w.Code != 500 || w.Header().Get("Set-Cookie") != "" {
		t.Fatalf("failed transaction returned status %d or changed the cookie", w.Code)
	}
	if _, err := db.ExecContext(ctx, "DROP TRIGGER fail_password_change_revoke"); err != nil {
		t.Fatal(err)
	}
	for _, token := range tokens {
		if _, err := service.Session(ctx, token); err != nil {
			t.Fatalf("failed transaction revoked a session: %v", err)
		}
	}
	w := change(tokens[0], origin, validBody)
	cookies := w.Result().Cookies()
	if w.Code != 204 || len(cookies) != 1 || cookies[0].Name != sessionCookie || cookies[0].MaxAge >= 0 {
		t.Fatalf("password change returned status %d or failed to expire the cookie", w.Code)
	}
	for _, token := range tokens {
		if w := change(token, origin, validBody); w.Code != 401 {
			t.Fatalf("change from a revoked session returned %d", w.Code)
		}
	}
}

func TestSessionUsesCurrentRoleForProtectedRoutes(t *testing.T) {
	ctx := t.Context()
	const username = "role-test-admin"
	const password = "disposable-role-test-password"
	dir := filepath.Join(t.TempDir(), "data")
	db, err := database.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	service := auth.New(db)
	setup, err := service.IssueSetupToken(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.CreateAdministrator(ctx, setup, username, password); err != nil {
		t.Fatal(err)
	}
	token, err := service.Login(ctx, username, password)
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := New(Options{Address: address, DataDir: dir}, db, http.NotFoundHandler(), log)
	request := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "http://"+address+"/api/v1"+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", "http://"+address)
		r.Header.Set("X-Role", "administrator")
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}

	w := request("GET", "/auth/session", "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"role":"administrator"`) || !strings.Contains(w.Body.String(), `"password:change"`) {
		t.Fatalf("administrator session returned %d: %s", w.Code, w.Body)
	}
	if _, err := db.ExecContext(ctx, "UPDATE administrators SET role = 'viewer' WHERE id = 1"); err != nil {
		t.Fatal(err)
	}
	w = request("GET", "/auth/session", "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"role":"viewer"`) || strings.Contains(w.Body.String(), `"password:change"`) {
		t.Fatalf("viewer session returned %d: %s", w.Code, w.Body)
	}
	if w := request("GET", "/server", ""); w.Code != 200 {
		t.Fatalf("viewer server read returned %d: %s", w.Code, w.Body)
	}
	if runtime.GOOS != "linux" {
		w := request("GET", "/server/services/detail?name=example.service", "")
		if w.Code != 501 || !strings.Contains(w.Body.String(), `"services_unsupported"`) {
			t.Fatalf("viewer service detail returned %d: %s", w.Code, w.Body)
		}
	}
	w = request("POST", "/auth/password", `{"currentPassword":"`+password+`","newPassword":"disposable-next-password"}`)
	if w.Code != 403 || !strings.Contains(w.Body.String(), `"permission_denied"`) || w.Header().Get("Set-Cookie") != "" {
		t.Fatalf("viewer password change returned %d: %s", w.Code, w.Body)
	}
	if w := request("POST", "/auth/logout", "{}"); w.Code != 204 {
		t.Fatalf("viewer logout returned %d: %s", w.Code, w.Body)
	}
	if w := request("GET", "/server", ""); w.Code != 401 {
		t.Fatalf("viewer session after logout returned %d: %s", w.Code, w.Body)
	}
	if w := request("POST", "/auth/logout", "{}"); w.Code != 204 || len(w.Result().Cookies()) != 1 || w.Result().Cookies()[0].MaxAge >= 0 {
		t.Fatalf("logout with a stale cookie returned %d or failed to clear the cookie", w.Code)
	}
}

func TestSetupWizardVerificationAndCompletion(t *testing.T) {
	ctx := t.Context()
	dir := filepath.Join(t.TempDir(), "data")
	db, err := database.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	service := auth.New(db)
	setupToken, err := service.IssueSetupToken(ctx)
	if err != nil {
		t.Fatal(err)
	}
	handler := New(Options{Address: address}, db, http.NotFoundHandler(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	request := func(method, path, body, token string) *httptest.ResponseRecorder {
		t.Helper()
		const origin = "http://" + address
		r := httptest.NewRequest(method, origin+"/api/v1"+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", origin)
		if token != "" {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	const completePath = "/setup/complete"
	if w := request("POST", completePath, "{}", ""); w.Code != 401 {
		t.Fatalf("anonymous setup completion returned %d", w.Code)
	}
	const validatePath = "/setup/validate-token"
	if w := request("POST", validatePath, `{"token":"invalid"}`, ""); w.Code != 403 {
		t.Fatalf("invalid token check returned %d", w.Code)
	}
	tokenBody := `{"token":"` + setupToken + `"}`
	for range 2 {
		if w := request("POST", validatePath, tokenBody, ""); w.Code != 204 {
			t.Fatalf("valid token check returned %d", w.Code)
		}
	}

	const username, password = "wizard-admin", "disposable-wizard-password"
	body := `{"token":"` + setupToken + `","username":"` + username + `","password":"` + password + `"}`
	if w := request("POST", "/setup/administrator", body, ""); w.Code != 201 {
		t.Fatalf("administrator creation returned %d: %s", w.Code, w.Body)
	}
	if w := request("POST", validatePath, tokenBody, ""); w.Code != 403 {
		t.Fatalf("used token check returned %d", w.Code)
	}
	session, err := service.Login(ctx, username, password)
	if err != nil {
		t.Fatal(err)
	}
	w := request("GET", "/auth/session", "", session)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"setupComplete":false`) ||
		!strings.Contains(w.Body.String(), `"discoverySources":null`) ||
		!strings.Contains(w.Body.String(), `"availableDiscoverySources":[`) {
		t.Fatalf("new account session returned %d: %s", w.Code, w.Body)
	}
	if _, err := db.ExecContext(ctx, "UPDATE administrators SET role = 'viewer'"); err != nil {
		t.Fatal(err)
	}
	if w := request("POST", completePath, `{"discoverySources":[]}`, session); w.Code != 403 {
		t.Fatalf("viewer setup completion returned %d", w.Code)
	}
	if err := service.CompleteSetup(ctx, session, auth.Administrator, []string{}); !errors.Is(err, auth.ErrInvalidSession) {
		t.Fatalf("setup completion using a stale role returned %v", err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE administrators SET role = 'administrator'"); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{`{"discoverySources":["projects"]}`, `{"discoverySources":["processes","processes"]}`} {
		if w := request("POST", completePath, body, session); w.Code != 400 ||
			!strings.Contains(w.Body.String(), `"invalid_discovery_sources"`) {
			t.Fatalf("invalid discovery choice returned %d: %s", w.Code, w.Body)
		}
	}
	if w := request("GET", "/auth/session", "", session); !strings.Contains(w.Body.String(), `"setupComplete":false`) ||
		!strings.Contains(w.Body.String(), `"discoverySources":null`) {
		t.Fatalf("rejected requests changed setup: %s", w.Body)
	}
	if w := request("POST", completePath, `{"discoverySources":[]}`, session); w.Code != 204 {
		t.Fatalf("administrator setup completion returned %d: %s", w.Code, w.Body)
	}
	if w := request("POST", completePath, "", session); w.Code != 204 {
		t.Fatalf("bodyless completion retry returned %d: %s", w.Code, w.Body)
	}
	if w := request("GET", "/auth/session", "", session); w.Code != 200 || !strings.Contains(w.Body.String(), `"setupComplete":true`) ||
		!strings.Contains(w.Body.String(), `"discoverySources":[]`) {
		t.Fatalf("completed session returned %d: %s", w.Code, w.Body)
	}
}

func BenchmarkHealth(b *testing.B) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := New(Options{Address: address}, nil, http.NotFoundHandler(), log)
	r := httptest.NewRequest("GET", "http://"+address+"/api/v1/health", nil)
	for b.Loop() {
		handler.ServeHTTP(httptest.NewRecorder(), r)
	}
}
