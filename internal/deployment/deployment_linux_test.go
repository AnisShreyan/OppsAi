//go:build linux

package deployment

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/AnisShreyan/OppsAi/internal/api"
	"github.com/AnisShreyan/OppsAi/internal/auth"
	"github.com/AnisShreyan/OppsAi/internal/database"
	"github.com/go-chi/chi/v5"
	"golang.org/x/sys/unix"
)

const (
	dashboard = "https://dashboard.example.com"
	static    = "https://sites.example.org"
	projectID = "test-project"
	folder    = "workspace-project"
)

func fixture(t *testing.T) (Handler, string, http.Handler) {
	t.Helper()
	workspace := t.TempDir()
	project := filepath.Join(workspace, folder)
	if err := os.Mkdir(project, 0700); err != nil {
		t.Fatal(err)
	}
	stateDir := t.TempDir()
	if err := os.Chmod(stateDir, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(filepath.Join(stateDir, "oppsai.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec("INSERT INTO projects (id,name,path,runtime,created_at) VALUES(?,?,?,?,?)",
		projectID, "Fixture", folder, "static", 1); err != nil {
		t.Fatal(err)
	}
	h := Handler{DB: db, Workspace: workspace, StateDir: stateDir, Origin: static}
	r := chi.NewRouter()
	h.Routes(r)
	writeFile(t, project, "index.html", "<p>first release</p>")
	return h, project, r
}

func writeFile(t *testing.T, parent, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(parent, name), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}

func deployRequest(t *testing.T, handler http.Handler, action string, code int) result {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/projects/"+projectID+"/deployment", strings.NewReader(`{"action":"`+action+`"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != code {
		t.Fatalf("%s: status %d, expected %d, body %s", action, rec.Code, code, rec.Body.String())
	}
	var response result
	if code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
	}
	return response
}

func assetRequest(handler http.Handler, host, method, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "http://"+host+path, nil)
	req.Header.Set("X-Forwarded-Host", "sites.example.org")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestStaticDeployPublishAndRollback(t *testing.T) {
	h, source, routes := fixture(t)
	if err := h.Validate(dashboard); err != nil {
		t.Fatal(err)
	}
	if err := h.Validate("https://SITES.EXAMPLE.ORG:8088"); !errors.Is(err, errUnavailable) {
		t.Fatalf("same hostname under a different origin port accepted: %v", err)
	}
	if err := h.Validate("https://éxample.org"); !errors.Is(err, errUnavailable) {
		t.Fatalf("an ambiguous non-ASCII dashboard hostname was accepted: %v", err)
	}
	for _, origin := range []string{"https://127.00.00.0x1", "https://sites.example.org:", "https://sites.example.org:99999"} {
		if _, err := staticOriginURL(origin); !errors.Is(err, errUnavailable) {
			t.Fatalf("invalid public origin %q accepted: %v", origin, err)
		}
	}
	writeFile(t, source, ".env", "hidden-data")
	writeFile(t, source, "style.css", "body { color: red }")

	deployRequest(t, routes, "rollback", http.StatusConflict)
	first := deployRequest(t, routes, "deploy", http.StatusOK)
	if !releasePattern.MatchString(first.Active) || first.Previous != "" ||
		first.URL != static+"/p/"+projectID+"/" {
		t.Fatalf("unexpected first deployment result: %+v", first)
	}
	assetPath := "/p/" + projectID + "/"
	serve := h.Static(dashboard)
	rec := assetRequest(serve, "sites.example.org", http.MethodGet, assetPath)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "first release") ||
		!strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") ||
		rec.Header().Get("Set-Cookie") != "" {
		t.Fatalf("static homepage or header policy mismatch: %d %s", rec.Code, rec.Body.String())
	}
	head := assetRequest(serve, "sites.example.org", http.MethodHead, assetPath+"style.css")
	if head.Code != http.StatusOK || head.Body.Len() != 0 || !strings.HasPrefix(head.Header().Get("Content-Type"), "text/css") {
		t.Fatalf("HEAD response mismatch: %d, %v", head.Code, head.Header())
	}
	move := assetRequest(serve, "sites.example.org", http.MethodGet, strings.TrimSuffix(assetPath, "/")+"?a=%2F%2Fother")
	if move.Code != http.StatusPermanentRedirect || move.Header().Get("Location") != assetPath+"?a=%2F%2Fother" {
		t.Fatalf("unexpected directory redirect: %d %q", move.Code, move.Header().Get("Location"))
	}
	for _, forbidden := range []struct{ host, path string }{
		{"dashboard.example.com", assetPath}, {"sites.example.org:8088", assetPath},
		{"sites.example.org", "/api/projects"}, {"sites.example.org", assetPath + ".env"},
		{"sites.example.org", assetPath + "%2E%2E/oppsai.db"}, {"sites.example.org", assetPath + "%2fstyle.css"},
		{"sites.example.org", assetPath + "/"}, {"sites.example.org", assetPath + "style.css/"},
	} {
		if code := assetRequest(serve, forbidden.host, http.MethodGet, forbidden.path).Code; code != http.StatusNotFound {
			t.Fatalf("served disallowed %q %q: %d", forbidden.host, forbidden.path, code)
		}
	}
	if rec := assetRequest(h.Static(static), "sites.example.org", http.MethodGet, assetPath); rec.Code != http.StatusNotFound {
		t.Fatalf("static files escaped configured Dashboard origin mismatch: %d", rec.Code)
	}

	writeFile(t, source, "index.html", "<p>second release</p>")
	next := deployRequest(t, routes, "deploy", http.StatusOK)
	if next.Active == first.Active || next.Previous != first.Active {
		t.Fatalf("unexpected release state %+v", next)
	}
	rec = assetRequest(h.Static(dashboard), "sites.example.org", http.MethodGet, assetPath)
	if !strings.Contains(rec.Body.String(), "second release") {
		t.Fatalf("new handler did not read persisted release: %d %q", rec.Code, rec.Body)
	}
	rollback := deployRequest(t, routes, "rollback", http.StatusOK)
	if rollback.Active != first.Active || rollback.Previous != next.Active {
		t.Fatalf("rollback did not swap the active release: %+v", rollback)
	}
	rec = assetRequest(serve, "sites.example.org", http.MethodGet, assetPath)
	if !strings.Contains(rec.Body.String(), "first release") {
		t.Fatalf("rollback did not restore prior project bytes: %d %q", rec.Code, rec.Body)
	}
}

func TestRejectedSourceDoesNotReplaceActiveRelease(t *testing.T) {
	h, source, routes := fixture(t)
	active := deployRequest(t, routes, "deploy", http.StatusOK)
	sourceIndex := filepath.Join(source, "index.html")
	for name, addUnsafeFile := range map[string]func(string) error{
		"symlink":  func(path string) error { return os.Symlink(sourceIndex, path) },
		"hardlink": func(path string) error { return os.Link(sourceIndex, path) },
		"fifo":     func(path string) error { return unix.Mkfifo(path, 0600) },
	} {
		t.Run(name, func(t *testing.T) {
			file := filepath.Join(source, "unsafe")
			if err := addUnsafeFile(file); err != nil {
				t.Fatal(err)
			}
			defer os.Remove(file)
			deployRequest(t, routes, "deploy", http.StatusUnprocessableEntity)
			state, err := loadState(h.projectDirectory(projectID))
			if err != nil || state.Active != active.Active {
				t.Fatalf("failed build changed active state: %+v %v", state, err)
			}
		})
	}

	releaseLock, err := operationLock(h.projectDirectory(projectID))
	if err != nil {
		t.Fatal(err)
	}
	defer releaseLock()
	if _, err := h.operate(context.Background(), projectID, folder, "deploy"); !errors.Is(err, errBusy) {
		t.Fatalf("concurrent deploy did not respect the operation lock: %v", err)
	}
}

func TestLoopbackStaticOriginAndAutoDeploy(t *testing.T) {
	workspace := t.TempDir()
	project := filepath.Join(workspace, folder)
	if err := os.Mkdir(project, 0700); err != nil {
		t.Fatal(err)
	}
	stateDir := t.TempDir()
	if err := os.Chmod(stateDir, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(filepath.Join(stateDir, "oppsai.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec("INSERT INTO projects (id,name,path,runtime,created_at) VALUES(?,?,?,?,?)",
		projectID, "Loopback", folder, "static", 1); err != nil {
		t.Fatal(err)
	}
	writeFile(t, project, "index.html", "<h1>Live cat site</h1>")

	h := Handler{DB: db, Workspace: workspace, StateDir: stateDir, Origin: "http://localhost:18089"}
	h.Init()
	if err := h.Validate("http://127.0.0.1:18088"); err != nil {
		t.Fatalf("expected loopback static origin validation to pass: %v", err)
	}
	liveURL, err := h.AutoDeploy(context.Background(), projectID, folder, "static")
	if err != nil {
		t.Fatalf("auto-deploy failed: %v", err)
	}
	wantURL := "http://localhost:18089/p/" + projectID + "/"
	if liveURL != wantURL {
		t.Fatalf("expected live URL %q, got %q", wantURL, liveURL)
	}

	serve := h.Static("http://127.0.0.1:18088")
	rec := assetRequest(serve, "localhost:18089", http.MethodGet, "/p/"+projectID+"/")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Live cat site") {
		t.Fatalf("expected loopback static asset to serve, got %d %q", rec.Code, rec.Body.String())
	}
	if code := assetRequest(serve, "127.0.0.1:18088", http.MethodGet, "/p/"+projectID+"/").Code; code != http.StatusNotFound {
		t.Fatalf("served static project on dashboard origin: %d", code)
	}

	// Subdomain routing serves uppercase static IDs at root without /p/ prefix.
	subStatic := assetRequest(serve, strings.ToLower(projectID)+".localhost:18089", http.MethodGet, "/")
	if subStatic.Code != http.StatusOK || !strings.Contains(subStatic.Body.String(), "Live cat site") {
		t.Fatalf("expected subdomain static project to serve at /, got %d %q", subStatic.Code, subStatic.Body.String())
	}

	// Subdomain routing reverse-proxies dynamic workloads and enforces ExcludedListeners.
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Set-Cookie", "oppsai_session=attacker")
		w.Header().Set("Clear-Site-Data", `"cookies"`)
		w.Header().Set("X-Accel-Redirect", "/api/session")
		w.Header().Set("Content-Security-Policy", "sandbox allow-same-origin")
		w.Header().Set("X-Forwarded-Cookie", r.Header.Get("Cookie"))
		if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = w.Write([]byte(`{"path":"` + r.URL.Path + `","host":"` + r.Header.Get("X-Forwarded-Host") + `"}`))
	}))
	defer backend.Close()
	parsedBackend, err := url.Parse(backend.URL)
	if err != nil {
		t.Fatal(err)
	}
	backendPort, err := strconv.Atoi(parsedBackend.Port())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO projects (id,name,path,runtime,created_at) VALUES(?,?,?,?,?)",
		"SVC01UPPER", "API Service", "api-svc", "python", 2); err != nil {
		t.Fatal(err)
	}
	h.Workloads = &fakeWorkloadManager{available: true, port: backendPort}
	serveWithProxy := h.Static("http://127.0.0.1:18088")
	apiRec := assetRequest(serveWithProxy, "svc01upper.localhost:18089", http.MethodGet, "/api/health")
	if apiRec.Code != http.StatusOK || !strings.Contains(apiRec.Body.String(), `"/api/health"`) {
		t.Fatalf("expected subdomain proxy to forward /api/health, got %d %q", apiRec.Code, apiRec.Body.String())
	}
	if code := assetRequest(serveWithProxy, "bad.sub.localhost:18089", http.MethodGet, "/").Code; code != http.StatusNotFound {
		t.Fatalf("multi-level subdomain should fail: %d", code)
	}
	h.Origin = "https://projects.example.test"
	public := h.Static("https://dashboard.example.test")
	if got := h.workloadLiveURL("SVC01UPPER", backendPort); got != "https://projects.example.test/p/SVC01UPPER/" {
		t.Fatalf("unexpected HTTPS workload link: %q", got)
	}
	publicAPI := assetRequest(public, "projects.example.test", http.MethodGet, "/p/SVC01UPPER/api/health")
	if publicAPI.Code != http.StatusOK || !strings.Contains(publicAPI.Body.String(), `"/api/health"`) {
		t.Fatalf("public project reverse proxy: %d %s", publicAPI.Code, publicAPI.Body.String())
	}
	publicStatic := assetRequest(public, "projects.example.test", http.MethodGet, "/p/"+projectID+"/")
	if publicStatic.Code != http.StatusOK || !strings.Contains(publicStatic.Body.String(), "Live cat site") {
		t.Fatalf("public static project: %d %s", publicStatic.Code, publicStatic.Body.String())
	}
	h.Origin = "https://dashboard.example.test"
	h.SharedOrigin = true
	shared := h.Static(h.Origin)
	req := httptest.NewRequest(http.MethodGet, "https://dashboard.example.test/p/SVC01UPPER/api/health", nil)
	req.Header.Set("Cookie", "oppsai_session=private")
	req.Header.Set("Authorization", "Bearer private")
	rec = httptest.NewRecorder()
	shared.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Security-Policy") != sharedProjectPolicy {
		t.Fatalf("shared project proxy: %d %v", rec.Code, rec.Header())
	}
	for _, header := range []string{"Set-Cookie", "Clear-Site-Data", "X-Accel-Redirect", "X-Forwarded-Cookie"} {
		if rec.Header().Get(header) != "" {
			t.Fatalf("unsafe response header %s", header)
		}
	}
	sharedStatic := assetRequest(shared, "dashboard.example.test", http.MethodGet, "/p/"+projectID+"/")
	if sharedStatic.Code != http.StatusOK || sharedStatic.Header().Get("Content-Security-Policy") != sharedProjectPolicy {
		t.Fatalf("shared static site: %d %v", sharedStatic.Code, sharedStatic.Header())
	}
	h.SharedOrigin = false
	h.Origin = "http://localhost:18089"
	h.ExcludedListeners = []string{"127.0.0.1:" + strconv.Itoa(backendPort)}
	if code := assetRequest(h.Static("http://127.0.0.1:18088"), "svc01upper.localhost:18089", http.MethodGet, "/").Code; code != http.StatusServiceUnavailable {
		t.Fatalf("excluded listener port must be blocked: %d", code)
	}
}

func TestPrivateStaticDeployment(t *testing.T) {
	h, source, _ := fixture(t)
	h.Origin = ""
	writeFile(t, source, "style.css", "body { color: blue; }")
	writeFile(t, source, "client.js", "alert(1)")
	service := auth.New(h.DB)
	const password = "private preview test password"
	if _, err := service.Setup(context.Background(), "owner", password); err != nil {
		t.Fatal(err)
	}
	token, session, err := service.Login(context.Background(), "owner", password)
	if err != nil {
		t.Fatal(err)
	}
	login := httptest.NewRecorder()
	auth.SetCookie(login, token, session)
	cookie := login.Result().Cookies()[0]
	router := api.New(api.Options{Database: h.DB, Auth: service, Origin: dashboard, Register: h.Routes})
	call := func(method, path, body string, signedIn bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Origin", dashboard)
		req.Header.Set("Content-Type", "application/json")
		if signedIn {
			req.AddCookie(cookie)
			req.Header.Set("X-CSRF-Token", session.CSRF)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	deployment := "/api/projects/" + projectID + "/deployment"
	rec := call(http.MethodPost, deployment, `{"action":"deploy"}`, true)
	var published result
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &published) != nil ||
		published.Active == "" || published.URL != "" || published.PreviewURL != deployment+"/preview/" {
		t.Fatalf("private deployment: %d %s", rec.Code, rec.Body)
	}
	if rec := call(http.MethodGet, published.PreviewURL, "", false); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated preview: %d", rec.Code)
	}
	rec = call(http.MethodGet, published.PreviewURL, "", true)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "first release") ||
		rec.Header().Get("Content-Security-Policy") != previewPolicy {
		t.Fatalf("preview: %d %s, CSP: %q", rec.Code, rec.Body, rec.Header().Get("Content-Security-Policy"))
	}
	if rec := call(http.MethodGet, published.PreviewURL+"style.css", "", true); rec.Code != http.StatusOK {
		t.Fatalf("preview stylesheet: %d", rec.Code)
	}
	if rec := call(http.MethodGet, published.PreviewURL+"client.js", "", true); rec.Code != http.StatusNotFound {
		t.Fatalf("preview served JavaScript: %d", rec.Code)
	}
}
