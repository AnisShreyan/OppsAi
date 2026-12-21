package recovery

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AnisShreyan/OppsAi/internal/database"
	"github.com/AnisShreyan/OppsAi/internal/incidents"
	"github.com/AnisShreyan/OppsAi/internal/platform"
	"github.com/go-chi/chi/v5"
)

type fakeServices struct {
	service platform.Service
	changes int
}

func (s *fakeServices) InspectService(context.Context, string) (platform.ServiceDiagnostic, error) {
	return platform.ServiceDiagnostic{Service: s.service}, nil
}

func (s *fakeServices) RestartFailedService(_ context.Context, name string) error {
	if name != s.service.Name || s.service.Status != "failed" {
		return errors.New("unexpected operation or target")
	}
	s.changes++
	s.service.Status, s.service.PID = "active", 100
	return nil
}

func TestApprovalRechecksTargetAndSessionAndVerifiesRestart(t *testing.T) {
	manager := &fakeServices{service: platform.Service{Name: "example.service", Status: "failed", Kind: "systemd", Manageable: true}}
	fingerprint := "service/example.service"
	var outcomes []string
	h := New(manager, func(context.Context, string) (string, bool, error) {
		return fingerprint, true, nil
	}, func(r *http.Request) (string, error) {
		return r.Header.Get("Test-Session"), nil
	}, func(_ *http.Request, _, _, outcome string) error {
		outcomes = append(outcomes, outcome)
		return nil
	})
	router := chi.NewRouter()
	h.Routes(router)

	plan := requestPlan(t, router)
	approvePath := "/incidents/one/recovery/" + plan.ID + "/approve"
	resp := request(t, router, approvePath, `{"confirmed":true}`, "wrong-session")
	if resp.Code != http.StatusConflict || manager.changes != 0 {
		t.Fatalf("wrong session triggered mutation: %d %s", resp.Code, resp.Body)
	}
	fingerprint = "service/new.service"
	manager.service.Name = "new.service"
	resp = request(t, router, approvePath, `{"confirmed":true}`, "session")
	if resp.Code != http.StatusConflict || manager.changes != 0 {
		t.Fatalf("changed incident target triggered mutation: %d %s", resp.Code, resp.Body)
	}
	fingerprint, manager.service.Name = "service/example.service", "example.service"
	plan = requestPlan(t, router)
	approvePath = "/incidents/one/recovery/" + plan.ID + "/approve"
	resp = request(t, router, approvePath, `{"confirmed":false}`, "session")
	if resp.Code != http.StatusBadRequest || manager.changes != 0 {
		t.Fatalf("implicit approval triggered mutation: %d %s", resp.Code, resp.Body)
	}
	resp = request(t, router, approvePath, `{"confirmed":true}`, "session")
	var confirmed result
	if err := json.Unmarshal(resp.Body.Bytes(), &confirmed); err != nil {
		t.Fatal(err)
	}
	if resp.Code != http.StatusOK || confirmed.Status != "verified" || confirmed.VerifiedAt == nil || manager.changes != 1 {
		t.Fatalf("explicit approval did not return a verified restart: %d %s", resp.Code, resp.Body)
	}
	if strings.Join(outcomes, ";") != "approved;verified" {
		t.Fatalf("incorrect audit events: %v", outcomes)
	}
	resp = request(t, router, approvePath, `{"confirmed":true}`, "session")
	if resp.Code != http.StatusConflict || manager.changes != 1 {
		t.Fatalf("approval replay triggered mutation: %d %s", resp.Code, resp.Body)
	}
}

func TestAuditFailureBlocksRestart(t *testing.T) {
	manager := &fakeServices{service: platform.Service{Name: "example.service", Status: "failed", Kind: "systemd", Manageable: true}}
	h := New(manager, func(context.Context, string) (string, bool, error) {
		return "service/example.service", true, nil
	}, func(*http.Request) (string, error) {
		return "session", nil
	}, func(*http.Request, string, string, string) error {
		return errors.New("database is read only")
	})
	router := chi.NewRouter()
	h.Routes(router)
	plan := requestPlan(t, router)
	resp := request(t, router, "/incidents/one/recovery/"+plan.ID+"/approve", `{"confirmed":true}`, "session")
	if resp.Code != http.StatusServiceUnavailable || manager.changes != 0 {
		t.Fatalf("unrecorded approval triggered mutation: %d %s", resp.Code, resp.Body)
	}
}

func TestVerificationRequiresAnActiveProcess(t *testing.T) {
	manager := &fakeServices{service: platform.Service{Name: "example.service", Status: "active", Kind: "systemd"}}
	h := New(manager, nil, nil, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, verified := h.verify(ctx, manager.service.Name, time.Millisecond); verified {
		t.Fatal("unit without a MainPID passed recovery verification")
	}
}

func requestPlan(t *testing.T, router http.Handler) planResponse {
	t.Helper()
	resp := request(t, router, "/incidents/one/recovery", "{}", "session")
	var plan planResponse
	if err := json.Unmarshal(resp.Body.Bytes(), &plan); err != nil {
		t.Fatal(err)
	}
	if resp.Code != http.StatusOK || plan.ID == "" || plan.Service != "example.service" || plan.Action != restart || plan.ObservedStatus != "failed" {
		t.Fatalf("unexpected plan response: %d %s", resp.Code, resp.Body)
	}
	return plan
}

func request(t *testing.T, router http.Handler, path, body, session string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Test-Session", session)
	resp := httptest.NewRecorder()
	router.ServeHTTP(resp, req)
	return resp
}

func TestDiagnosisCannotGrantOrChangeRestart(t *testing.T) {
	manager := &fakeServices{service: platform.Service{Name: "example.service", Status: "failed", Kind: "systemd", Manageable: true}}
	h := New(manager, func(context.Context, string) (string, bool, error) {
		return "service/example.service", true, nil
	}, func(*http.Request) (string, error) {
		return "session", nil
	}, func(*http.Request, string, string, string) error {
		return nil
	})
	router := chi.NewRouter()
	h.Routes(router)
	cases := []struct {
		name, reply string
		status      int
	}{
		{"different unit", `{"unit":"other.service","action":"restart","diagnosis":"Failed."}`, http.StatusBadGateway},
		{"unknown action", `{"unit":"example.service","action":"stop","diagnosis":"Failed."}`, http.StatusBadGateway},
		{"unexpected field", `{"unit":"example.service","action":"restart","diagnosis":"Failed.","approved":true}`, http.StatusBadGateway},
		{"observe", `{"unit":"example.service","action":"observe","diagnosis":"Collect more evidence."}`, http.StatusOK},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			h.SetDiagnosis(func(context.Context, string, map[string]any) (string, error) { return tt.reply, nil })
			resp := request(t, router, "/incidents/one/recovery", `{"diagnose":true}`, "session")
			if resp.Code != tt.status || manager.changes != 0 {
				t.Fatalf("unexpected diagnosis result: %d %s", resp.Code, resp.Body)
			}
			if tt.status == http.StatusOK {
				var plan planResponse
				if err := json.Unmarshal(resp.Body.Bytes(), &plan); err != nil || plan.ID != "" || plan.ExpiresAt != nil || plan.Action != "observe" {
					t.Fatalf("advisory response issued an approval: %s", resp.Body)
				}
			}
		})
	}
}

func TestAutoRestartRequiresAgentAllowlistAndAudit(t *testing.T) {
	ctx := t.Context()
	db, err := database.Open(filepath.Join(t.TempDir(), "oppsai.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := incidents.Store{DB: db}
	unit := "example.service"
	if err := store.Record(ctx, []incidents.Observation{
		{Key: "service/" + unit, Title: "Failed service", Severity: "critical", Active: true},
	}, time.Now()); err != nil {
		t.Fatal(err)
	}
	manager := &fakeServices{service: platform.Service{Name: unit, Status: "failed", Kind: "systemd"}}
	h := New(manager, store.Fingerprint, nil, nil)
	auditCalled := 0
	auditError := errors.New("audit storage unavailable")
	audit := func(context.Context, string, string, string) error {
		auditCalled++
		return auditError
	}
	if err := h.autoRestart(ctx, db, unit, audit); err != nil || auditCalled != 0 || manager.changes != 0 {
		t.Fatalf("unallowlisted unit reached dispatch: %v", err)
	}
	manager.service.Manageable = true
	if err := h.autoRestart(ctx, db, unit, audit); !errors.Is(err, auditError) || auditCalled != 1 || manager.changes != 0 {
		t.Fatalf("automatic action bypassed its required audit: %v", err)
	}
}

func TestAIRecoveryFromFailedServiceWithoutIncident(t *testing.T) {
	manager := &fakeServices{service: platform.Service{Name: "crashed.service", Status: "failed", Kind: "systemd", Manageable: true}}
	var fingerprint string
	h := New(manager, func(context.Context, string) (string, bool, error) {
		return fingerprint, fingerprint != "", nil
	}, func(r *http.Request) (string, error) {
		return r.Header.Get("Test-Session"), nil
	}, func(*http.Request, string, string, string) error { return nil })
	h.SetIncidentOpener(func(_ context.Context, unit string) (string, error) {
		fingerprint = "service/" + unit
		return "fresh", nil
	})
	h.SetDiagnosisWithModel(func(_ context.Context, _ string, _ map[string]any, model, effort string) (string, error) {
		if model != "repair-model" || effort != "low" {
			t.Fatalf("model settings were lost: %q %q", model, effort)
		}
		return `{"unit":"crashed.service","action":"restart","diagnosis":"Restart after a transient failure."}`, nil
	})
	router := chi.NewRouter()
	h.Routes(router)
	prepare := request(t, router, "/services/crashed.service/recovery-incident", "", "session")
	if prepare.Code != http.StatusOK || fingerprint != "service/crashed.service" || manager.changes != 0 {
		t.Fatalf("unexpected preparation result: %d %s", prepare.Code, prepare.Body)
	}
	planResp := request(t, router, "/incidents/fresh/recovery", `{"diagnose":true,"model":"repair-model","effort":"low"}`, "session")
	var plan planResponse
	if err := json.Unmarshal(planResp.Body.Bytes(), &plan); err != nil || planResp.Code != http.StatusOK || plan.ID == "" || manager.changes != 0 {
		t.Fatalf("unexpected plan: %d %s", planResp.Code, planResp.Body)
	}
	approved := request(t, router, "/incidents/fresh/recovery/"+plan.ID+"/approve", `{"confirmed":true}`, "session")
	if approved.Code != http.StatusOK || manager.changes != 1 || !strings.Contains(approved.Body.String(), `"status":"verified"`) {
		t.Fatalf("unexpected restart result: %d %s", approved.Code, approved.Body)
	}
}

func TestJournalEvidenceForDiagnosis(t *testing.T) {
	h := &Handler{}
	h.SetLogReader(func(_ context.Context, unit string) (string, error) {
		if unit != "demo.service" {
			t.Fatalf("wrong journal: %s", unit)
		}
		return "unrelated entry\nERROR password=hidden connection refused\n", nil
	})
	logs, status := h.serviceLogEvidence(context.Background(), "demo.service", "error")
	if status != "retrieved" || !strings.Contains(logs, "connection refused") ||
		strings.Contains(logs, "hidden") || strings.Contains(logs, "unrelated") {
		t.Fatalf("unexpected journal evidence %q %s", logs, status)
	}
	h.SetDiagnosisWithModel(func(_ context.Context, prompt string, _ map[string]any, model, effort string) (string, error) {
		if !strings.Contains(prompt, "connection refused") || strings.Contains(prompt, "hidden") {
			t.Fatal("diagnosis did not receive filtered and redacted logs")
		}
		return `{"unit":"demo.service","action":"observe","diagnosis":"Check the upstream service."}`, nil
	})
	_, err := h.diagnoseService(context.Background(), platform.ServiceDiagnostic{Service: platform.Service{Name: "demo.service"}}, logs, status, "", "")
	if err != nil {
		t.Fatal(err)
	}
}
