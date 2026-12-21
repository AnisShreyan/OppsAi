package recovery

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AnisShreyan/OppsAi/internal/database"
	"github.com/AnisShreyan/OppsAi/internal/platform"
	"github.com/AnisShreyan/OppsAi/internal/rag"
	"github.com/go-chi/chi/v5"
)

type fakeServiceControl struct {
	fakeServices
	lastAction string
}

func (s *fakeServiceControl) List(context.Context) ([]platform.Service, error) {
	return []platform.Service{s.service}, nil
}

func (s *fakeServiceControl) Logs(context.Context, string) (string, error) {
	return "INFO boot\nERROR config parse failed: Token sk-secretkey1234567890", nil
}

func (s *fakeServiceControl) Change(_ context.Context, name, action string) error {
	s.lastAction = action
	s.service.Status = "active"
	s.service.PID = 4242
	return nil
}

func TestProcessRAGRanksEvidenceAcrossSources(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("INSERT INTO projects (id,name,path,runtime,created_at) VALUES(?,?,?,?,?)", "proj1", "API", "api", "node", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO incidents (id,fingerprint,title,severity,summary,first_seen,last_seen) VALUES(?,?,?,?,?,?,?)",
		"inc1", "service/api.service", "api.service stopped", "high", "EADDRINUSE port 8080", 1, 2); err != nil {
		t.Fatal(err)
	}

	svc := &fakeServiceControl{fakeServices: fakeServices{service: platform.Service{
		Name: "api.service", Status: "inactive", Kind: "systemd", Manageable: true,
	}}}
	h := New(svc, func(context.Context, string) (string, bool, error) { return "", false, nil },
		func(r *http.Request) (string, error) { return "s1", nil },
		func(*http.Request, string, string, string) error { return nil },
	)
	h.SetDB(db)
	h.SetServiceManager(svc)
	h.SetLogReader(svc.Logs)
	h.SetProjectRAG(func(context.Context, string, string) ([]rag.Chunk, error) {
		return []rag.Chunk{{Path: "server.js", StartLine: 1, EndLine: 5, Score: 1.5, Snippet: "app.listen(process.env.PORT || 8080)"}}, nil
	})
	h.SetInventory(func(context.Context) ([]platform.InventoryItem, error) {
		return []platform.InventoryItem{{Service: svc.service, ProjectPath: "api", Ports: []string{"127.0.0.1:8080"}}}, nil
	})

	r := chi.NewRouter()
	h.Routes(r)

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/recovery/process/rag?name=api.service&kind=systemd&status=inactive&projectPath=api&manageable=true&q=config", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var report processRAGReport
	if err := json.Unmarshal(rec.Body.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if report.SearchMode != "hybrid-local" || report.IndexedDocs < 4 || len(report.Chunks) == 0 || !report.Capabilities.CanStart || report.Capabilities.ProjectID != "proj1" {
		t.Fatalf("unexpected RAG report: %+v", report)
	}
	for _, ch := range report.Chunks {
		if strings.Contains(ch.Snippet, "sk-secretkey1234567890") {
			t.Fatalf("secret leaked in RAG chunk: %s", ch.Snippet)
		}
	}
}

func TestProcessDiagnoseAndApproveAcrossSystemdWorkloadAndObserve(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("INSERT INTO projects (id,name,path,runtime,created_at) VALUES(?,?,?,?,?)", "app1", "WebAPI", "webapi", "docker", 1); err != nil {
		t.Fatal(err)
	}

	svc := &fakeServiceControl{fakeServices: fakeServices{service: platform.Service{
		Name: "worker.service", Status: "inactive", Kind: "systemd", Manageable: true,
	}}}
	h := New(svc, func(context.Context, string) (string, bool, error) { return "", false, nil },
		func(r *http.Request) (string, error) { return r.Header.Get("Test-Session"), nil },
		func(*http.Request, string, string, string) error { return nil },
	)
	h.SetDB(db)
	h.SetServiceManager(svc)
	h.SetLogReader(svc.Logs)

	var gotModel, gotEffort string
	nextReply := `{"action":"systemd_start","diagnosis":"Service is inactive after reboot.","commands":["systemctl start worker.service"],"checkCommand":"systemctl show worker.service","risk":"Brief startup"}`
	h.SetDiagnosisWithModel(func(_ context.Context, _ string, _ map[string]any, model, effort string) (string, error) {
		gotModel, gotEffort = model, effort
		return nextReply, nil
	})
	h.SetWorkloadRunner(func(_ context.Context, id, _, _, action string) (platform.WorkloadResult, string, error) {
		return platform.WorkloadResult{Active: "REL1", Running: true, Verified: true, Port: 4100}, "https://app1.example.test/p/app1/", nil
	})
	h.worker = &repairWorker{healthy: true}

	r := chi.NewRouter()
	h.Routes(r)

	// 1. Inactive systemd unit -> diagnose (systemd_start) -> approve -> verified active.
	diagRec := request(t, r, "/recovery/process/diagnose",
		`{"name":"worker.service","kind":"systemd","status":"inactive","manageable":true,"model":"gpt-5-codex","effort":"high"}`, "sess1")
	if diagRec.Code != http.StatusOK {
		t.Fatalf("diagnose status %d: %s", diagRec.Code, diagRec.Body.String())
	}
	if gotModel != "gpt-5-codex" || gotEffort != "high" {
		t.Fatalf("model/effort not propagated: %q %q", gotModel, gotEffort)
	}
	var diag processDiagnosisResponse
	if err := json.Unmarshal(diagRec.Body.Bytes(), &diag); err != nil {
		t.Fatal(err)
	}
	if !diag.Executable || diag.ID == "" || diag.Action != actionSystemdStart {
		t.Fatalf("unexpected diagnosis plan: %+v", diag)
	}

	// Wrong session cannot approve.
	wrong := request(t, r, "/recovery/process/"+diag.ID+"/approve", `{"confirmed":true}`, "other-sess")
	if wrong.Code != http.StatusConflict {
		t.Fatalf("expected 409 for wrong session, got %d", wrong.Code)
	}

	diagRec2 := request(t, r, "/recovery/process/diagnose",
		`{"name":"worker.service","kind":"systemd","status":"inactive","manageable":true}`, "sess1")
	var diag2 processDiagnosisResponse
	_ = json.Unmarshal(diagRec2.Body.Bytes(), &diag2)
	okRec := request(t, r, "/recovery/process/"+diag2.ID+"/approve", `{"confirmed":true}`, "sess1")
	if okRec.Code != http.StatusOK || svc.lastAction != "start" || !strings.Contains(okRec.Body.String(), `"verified"`) {
		t.Fatalf("expected verified start, got %d %s (action=%s)", okRec.Code, okRec.Body.String(), svc.lastAction)
	}

	// 2. Project container -> workload_restart -> returns liveUrl.
	nextReply = `{"action":"workload_restart","diagnosis":"Container exited; restart restores service.","commands":["restart webapi"],"checkCommand":"GET /","risk":"Brief interruption"}`
	wlDiag := request(t, r, "/recovery/process/diagnose",
		`{"name":"oppsai-app1","kind":"podman","status":"exited","projectPath":"webapi"}`, "sess1")
	var wlPlan processDiagnosisResponse
	_ = json.Unmarshal(wlDiag.Body.Bytes(), &wlPlan)
	if !wlPlan.Executable || wlPlan.Action != actionWorkloadRestart {
		t.Fatalf("expected workload_restart plan, got %+v", wlPlan)
	}
	wlOk := request(t, r, "/recovery/process/"+wlPlan.ID+"/approve", `{"confirmed":true}`, "sess1")
	if wlOk.Code != http.StatusOK || !strings.Contains(wlOk.Body.String(), `"https://app1.example.test/p/app1/"`) {
		t.Fatalf("expected verified workload liveUrl, got %d %s", wlOk.Code, wlOk.Body.String())
	}

	// 3. Unmanaged process -> observe only (no approval plan).
	nextReply = `{"action":"observe","diagnosis":"Unallowlisted host process.","commands":["ps -p 999"],"checkCommand":"ss -lntp","risk":"Manual review"}`
	obsRec := request(t, r, "/recovery/process/diagnose",
		`{"name":"custom-daemon","kind":"process","status":"running","pid":999}`, "sess1")
	var obs processDiagnosisResponse
	_ = json.Unmarshal(obsRec.Body.Bytes(), &obs)
	if obs.Executable || obs.ID != "" || obs.Action != actionObserve {
		t.Fatalf("expected observe-only plan without approval, got %+v", obs)
	}
}
