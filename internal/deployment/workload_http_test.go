package deployment

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AnisShreyan/OppsAi/internal/database"
	"github.com/go-chi/chi/v5"
)

func TestComposeProjectsRejectManagedWorkloads(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "oppsai.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("INSERT INTO projects (id,name,path,runtime,created_at) VALUES(?,?,?,?,?)",
		"comp1", "Compose app", "compose-app", "compose", 1); err != nil {
		t.Fatal(err)
	}
	h := Handler{DB: db, Workspace: t.TempDir(), StateDir: t.TempDir()}
	r := chi.NewRouter()
	h.Routes(r)

	for _, tc := range []struct {
		method, path, body string
	}{
		{http.MethodPut, "/projects/comp1/configuration", `{"runtime":"docker","port":8080,"healthPath":"/"}`},
		{http.MethodPatch, "/projects/comp1/environment", `{"set":{"FOO":"bar"}}`},
		{http.MethodPost, "/projects/comp1/deployment", `{"action":"deploy"}`},
		{http.MethodGet, "/projects/comp1/deployment", ""},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		if tc.body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s %s: status %d, expected %d (%s)", tc.method, tc.path, rec.Code, http.StatusBadRequest, rec.Body.String())
		}
	}
}
