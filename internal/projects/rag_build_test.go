package projects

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
)

func TestRAGIndexingExcludesSecretsAndRanksMatches(t *testing.T) {
	workspace := t.TempDir()
	db, err := database.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	projectDir := filepath.Join(workspace, "demo")
	for _, dir := range []string{
		projectDir,
		filepath.Join(projectDir, "src"),
		filepath.Join(projectDir, ".git"),
		filepath.Join(projectDir, "node_modules", "pkg"),
	} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	files := map[string]string{
		"package.json":              `{"name":"demo","scripts":{"start":"node src/server.js"}}`,
		"src/server.js":             "const http = require('http');\n// handles healthcheck endpoint\nconsole.log('ready');\n",
		"src/other.js":              "export const value = 42;\n",
		".env":                      "SECRET=should-not-be-indexed\n",
		".git/config":               "[core]\n",
		"node_modules/pkg/index.js": "module.exports = 'ignored';\n",
		"binary.bin":                "abc\x00def",
	}
	for rel, content := range files {
		if err := os.WriteFile(filepath.Join(projectDir, rel), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec("INSERT INTO projects (id,name,path,runtime,created_at) VALUES(?,?,?,?,?)", "p1", "Demo", "demo", "unknown", 1); err != nil {
		t.Fatal(err)
	}

	h := Handler{DB: db, Workspace: workspace}
	r := chi.NewRouter()
	h.Routes(r)

	req := httptest.NewRequest(http.MethodGet, "/projects/p1/rag?q=healthcheck", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("rag status %d: %s", rec.Code, rec.Body.String())
	}
	var result RAGResult
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.IndexedFiles != 3 || len(result.Chunks) < 1 || result.Chunks[0].Path != "src/server.js" {
		t.Fatalf("unexpected RAG result: %+v", result)
	}
	for _, chunk := range result.Chunks {
		if chunk.Path == ".env" || strings.HasPrefix(chunk.Path, ".git") || strings.HasPrefix(chunk.Path, "node_modules") || chunk.Path == "binary.bin" {
			t.Fatalf("excluded path leaked into RAG result: %s", chunk.Path)
		}
	}
}

func TestProjectBuildReviewAndApply(t *testing.T) {
	workspace := t.TempDir()
	db, err := database.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	projectDir := filepath.Join(workspace, "app")
	if err := os.MkdirAll(projectDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projectDir, "README.md"), []byte("Initial\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projectDir, "obsolete.txt"), []byte("old\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO projects (id,name,path,runtime,created_at) VALUES(?,?,?,?,?)", "p2", "App", "app", "unknown", 1); err != nil {
		t.Fatal(err)
	}

	var capturedPrompt, capturedModel, capturedEffort string
	var buildError error
	h := Handler{
		DB:          db,
		Workspace:   workspace,
		AIConnected: func() bool { return true },
		Build: func(_ context.Context, prompt string, _ map[string]any, model, effort string) (string, *BuildUsage, error) {
			capturedPrompt, capturedModel, capturedEffort = prompt, model, effort
			if buildError != nil {
				return "", nil, buildError
			}
			return `{
				"summary":"Added Node entrypoint and removed obsolete file",
				"files":[
					{"path":"package.json","action":"upsert","content":"{\"name\":\"app\"}\n"},
					{"path":"src/index.js","action":"upsert","content":"console.log('hi');\n"},
					{"path":"README.md","action":"upsert","content":"Updated\n"},
					{"path":"obsolete.txt","action":"delete","content":""}
				]
			}`, &BuildUsage{InputTokens: 100, OutputTokens: 50, TotalTokens: 150}, nil
		},
	}
	r := chi.NewRouter()
	h.Routes(r)

	buildError = errors.New("Codex turn failed: selected model unavailable")
	failed := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/projects/p2/build", strings.NewReader(`{"prompt":"test"}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(failed, req)
	if failed.Code != 422 || !strings.Contains(failed.Body.String(), buildError.Error()) {
		t.Fatalf("expected provider error, got %d %s", failed.Code, failed.Body.String())
	}
	buildError = nil

	buildReq := httptest.NewRequest(http.MethodPost, "/projects/p2/build", strings.NewReader(`{"prompt":"Set up Node app","model":"o4-mini","effort":"high"}`))
	buildReq.Header.Set("Content-Type", "application/json")
	buildRec := httptest.NewRecorder()
	r.ServeHTTP(buildRec, buildReq)
	if buildRec.Code != http.StatusOK {
		t.Fatalf("build status %d: %s", buildRec.Code, buildRec.Body.String())
	}
	if !strings.Contains(capturedPrompt, "README.md") || !strings.Contains(capturedPrompt, "never prefix paths with app/") || capturedModel != "o4-mini" || capturedEffort != "high" {
		t.Fatalf("unexpected builder call: model=%q effort=%q prompt=%q", capturedModel, capturedEffort, capturedPrompt)
	}
	var proposal struct {
		Summary string      `json:"summary"`
		Usage   *BuildUsage `json:"usage"`
		Files   []BuildFile `json:"files"`
	}
	if err := json.Unmarshal(buildRec.Body.Bytes(), &proposal); err != nil {
		t.Fatal(err)
	}
	if proposal.Usage == nil || proposal.Usage.TotalTokens != 150 || len(proposal.Files) != 4 || proposal.Files[2].Status != "update" || proposal.Files[3].Status != "delete" {
		t.Fatalf("unexpected proposal: %+v", proposal)
	}
	// Review-only step must not modify workspace yet.
	if _, err := os.Stat(filepath.Join(projectDir, "package.json")); !os.IsNotExist(err) {
		t.Fatalf("build wrote files before apply: %v", err)
	}

	applyBody, _ := json.Marshal(map[string]any{"files": proposal.Files})
	applyReq := httptest.NewRequest(http.MethodPost, "/projects/p2/build/apply", strings.NewReader(string(applyBody)))
	applyReq.Header.Set("Content-Type", "application/json")
	applyRec := httptest.NewRecorder()
	r.ServeHTTP(applyRec, applyReq)
	if applyRec.Code != http.StatusOK {
		t.Fatalf("apply status %d: %s", applyRec.Code, applyRec.Body.String())
	}
	var applied struct {
		Applied int    `json:"applied"`
		Runtime string `json:"runtime"`
	}
	if err := json.Unmarshal(applyRec.Body.Bytes(), &applied); err != nil {
		t.Fatal(err)
	}
	if applied.Applied != 4 || applied.Runtime != "node" {
		t.Fatalf("unexpected apply result: %+v", applied)
	}
	if _, err := os.Stat(filepath.Join(projectDir, "obsolete.txt")); !os.IsNotExist(err) {
		t.Fatalf("deleted file still exists: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(projectDir, "src/index.js")); err != nil || string(data) != "console.log('hi');\n" {
		t.Fatalf("written file mismatch: %q, %v", data, err)
	}
	var storedRuntime string
	if err := db.QueryRow("SELECT runtime FROM projects WHERE id='p2'").Scan(&storedRuntime); err != nil || storedRuntime != "node" {
		t.Fatalf("expected runtime updated to node, got %q (%v)", storedRuntime, err)
	}
}

func TestApplyBuildAutoDeployReturnsLiveURLAndNonFatalError(t *testing.T) {
	workspace := t.TempDir()
	db, err := database.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	projectDir := filepath.Join(workspace, "cats")
	if err := os.MkdirAll(projectDir, 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO projects (id,name,path,runtime,created_at) VALUES(?,?,?,?,?)", "cats-id", "Cats", "cats", "unknown", 1); err != nil {
		t.Fatal(err)
	}

	var shouldFail bool
	h := Handler{
		DB:          db,
		Workspace:   workspace,
		AIConnected: func() bool { return true },
		AutoDeploy: func(_ context.Context, id, folder, runtime string) (string, error) {
			if shouldFail {
				return "", errors.New("systemd unit failed")
			}
			return "http://localhost:18089/p/" + id + "/", nil
		},
	}
	r := chi.NewRouter()
	h.Routes(r)

	body := `{"files":[{"path":"index.html","action":"upsert","content":"<h1>Cats</h1>\n"}]}`
	req := httptest.NewRequest(http.MethodPost, "/projects/cats-id/build/apply", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var first struct {
		Runtime     string `json:"runtime"`
		LiveURL     string `json:"liveUrl"`
		DeployError string `json:"deployError"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &first); err != nil {
		t.Fatal(err)
	}
	if first.Runtime != "static" || first.LiveURL != "http://localhost:18089/p/cats-id/" || first.DeployError != "" {
		t.Fatalf("unexpected apply live URL response: %+v", first)
	}

	shouldFail = true
	req2 := httptest.NewRequest(http.MethodPost, "/projects/cats-id/build/apply", strings.NewReader(body))
	req2.Header.Set("Content-Type", "application/json")
	rec2 := httptest.NewRecorder()
	r.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected non-fatal 200 when auto-deploy errors, got %d: %s", rec2.Code, rec2.Body.String())
	}
	var second struct {
		LiveURL     string `json:"liveUrl"`
		DeployError string `json:"deployError"`
	}
	if err := json.Unmarshal(rec2.Body.Bytes(), &second); err != nil {
		t.Fatal(err)
	}
	if second.LiveURL != "" || !strings.Contains(second.DeployError, "automatic deployment failed") {
		t.Fatalf("expected deployError on failed auto-deploy, got %+v", second)
	}
}

func TestBuildAndDraftMapTimeoutTo408InsteadOf502(t *testing.T) {
	workspace := t.TempDir()
	db, err := database.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := os.MkdirAll(filepath.Join(workspace, "app"), 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO projects (id,name,path,runtime,created_at) VALUES(?,?,?,?,?)", "p3", "App", "app", "unknown", 1); err != nil {
		t.Fatal(err)
	}
	h := Handler{
		DB:          db,
		Workspace:   workspace,
		AIConnected: func() bool { return true },
		Generate: func(context.Context, string, map[string]any) (string, error) {
			return "", context.DeadlineExceeded
		},
		Build: func(context.Context, string, map[string]any, string, string) (string, *BuildUsage, error) {
			return "", nil, context.DeadlineExceeded
		},
	}
	r := chi.NewRouter()
	h.Routes(r)

	buildReq := httptest.NewRequest(http.MethodPost, "/projects/p3/build", strings.NewReader(`{"prompt":"Create API"}`))
	buildReq.Header.Set("Content-Type", "application/json")
	buildRec := httptest.NewRecorder()
	r.ServeHTTP(buildRec, buildReq)
	if buildRec.Code != http.StatusRequestTimeout {
		t.Fatalf("expected 408 on timeout, got %d: %s", buildRec.Code, buildRec.Body.String())
	}
}
