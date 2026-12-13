package recovery

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AnisShreyan/OppsAi/internal/platform"
	"github.com/go-chi/chi/v5"
)

type fakeServices struct {
	service platform.Service
	changes int
}

func (s *fakeServices) List(context.Context) ([]platform.Service, error) {
	return []platform.Service{s.service}, nil
}

func (*fakeServices) Logs(context.Context, string) (string, error) {
	return "", errors.New("unexpected log retrieval")
}

func (s *fakeServices) Change(_ context.Context, name string, action string) error {
	if name != s.service.Name || action != restart {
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
