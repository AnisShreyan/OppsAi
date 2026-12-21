package recovery

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/AnisShreyan/OppsAi/internal/platform"
	"github.com/go-chi/chi/v5"
)

type repairWorker struct {
	healthy bool
	repairs int
}

func (w *repairWorker) Workload(_ context.Context, req platform.WorkloadRequest) (platform.WorkloadResult, error) {
	if req.Action == "worker-repair" {
		w.repairs++
		return platform.WorkloadResult{Verified: w.healthy}, nil
	}
	return platform.WorkloadResult{}, nil
}

func TestWorkerRepairApproval(t *testing.T) {
	for _, healthy := range []bool{true, false} {
		w := &repairWorker{healthy: healthy}
		h := New(nil, nil, func(r *http.Request) (string, error) {
			return r.Header.Get("Test-Session"), nil
		}, func(*http.Request, string, string, string) error { return nil })
		h.SetWorkerManager(w)
		router := chi.NewRouter()
		h.Routes(router)
		resp := request(t, router, "/recovery/podman-worker", "{}", "session")
		var plan struct {
			ID             string `json:"id"`
			Command, Check []string
		}
		if err := json.Unmarshal(resp.Body.Bytes(), &plan); err != nil || resp.Code != 200 ||
			plan.ID == "" || len(plan.Command) != 4 || plan.Command[3] != "oppsai-podman.service" ||
			len(plan.Check) != 7 || plan.Check[4] != "info" {
			t.Fatalf("unexpected plan: %d %s", resp.Code, resp.Body)
		}
		path := "/recovery/podman-worker/" + plan.ID + "/approve"
		if request(t, router, path, `{"confirmed":true}`, "other").Code != 409 ||
			request(t, router, path, `{"confirmed":false}`, "session").Code != 400 || w.repairs != 0 {
			t.Fatal("repair dispatched without valid approval")
		}
		resp = request(t, router, path, `{"confirmed":true}`, "session")
		var outcome result
		if err := json.Unmarshal(resp.Body.Bytes(), &outcome); err != nil || (outcome.Status == "verified") != healthy ||
			(resp.Code == 200) != healthy || w.repairs != 1 {
			t.Fatalf("unexpected outcome: %d %s", resp.Code, resp.Body)
		}
		if request(t, router, path, `{"confirmed":true}`, "session").Code != 409 || w.repairs != 1 {
			t.Fatal("approval was replayed")
		}
	}
}
