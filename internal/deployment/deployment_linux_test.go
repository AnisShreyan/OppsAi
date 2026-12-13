//go:build linux

package deployment

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
