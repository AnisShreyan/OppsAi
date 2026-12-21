package recovery

import (
	"net/http"
	"time"

	"github.com/AnisShreyan/OppsAi/internal/api"
	"github.com/AnisShreyan/OppsAi/internal/platform"
	"github.com/go-chi/chi/v5"
)

const workerKey = "oppsai-rootless-worker"

func (h *Handler) SetWorkerManager(worker platform.WorkloadManager) { h.worker = worker }

func (h *Handler) workerSession(w http.ResponseWriter, r *http.Request) (string, bool) {
	if h.worker == nil || h.sessionID == nil || h.audit == nil {
		api.Error(w, http.StatusServiceUnavailable, "Worker recovery is unavailable.")
		return "", false
	}
	session, err := h.sessionID(r)
	if err != nil || session == "" {
		api.Error(w, http.StatusUnauthorized, "An active session is required.")
		return "", false
	}
	return session, true
}

func (h *Handler) planWorker(w http.ResponseWriter, r *http.Request) {
	session, ok := h.workerSession(w, r)
	if !ok || !h.enter(w) {
		return
	}
	defer func() { <-h.slots }()
	state, err := h.worker.Workload(r.Context(), platform.WorkloadRequest{Action: "worker-repair-check"})
	if err != nil {
		api.Error(w, http.StatusServiceUnavailable, "Could not check the guided rootless worker. Its user bus or agent configuration may be unavailable.")
		return
	}
	if state.Verified {
		api.JSON(w, http.StatusOK, map[string]string{"status": "healthy"})
		return
	}
	plan, err := h.approvals.Issue(session, workerKey, workerKey, time.Now())
	if err != nil {
		h.failure(w, err)
		return
	}
	api.JSON(w, http.StatusOK, map[string]any{
		"status": "approval_required", "id": plan.ID, "expiresAt": plan.ExpiresAt,
		"command": []string{"/usr/bin/systemctl", "--user", "restart", "oppsai-podman.service"},
		"check":   []string{"/usr/bin/podman", "--remote", "--url", "unix:///run/oppsai-deploy-engine/podman.sock", "info", "--format", "{{.Host.Security.Rootless}}"},
	})
}

func (h *Handler) approveWorker(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Confirmed bool `json:"confirmed"`
	}
	if !api.Decode(w, r, &input) {
		return
	}
	if !input.Confirmed {
		api.Error(w, http.StatusBadRequest, "Explicit confirmation is required.")
		return
	}
	session, ok := h.workerSession(w, r)
	if !ok || !h.enter(w) {
		return
	}
	defer func() { <-h.slots }()
	plan, finish, err := h.approvals.Claim(chi.URLParam(r, "planId"), session, workerKey, time.Now())
	if err != nil {
		h.failure(w, err)
		return
	}
	dispatched := false
	defer func() { finish(time.Now(), dispatched) }()
	const event = "recovery.podman-worker"
	if h.audit(r, event, plan.ID, "approved") != nil {
		api.Error(w, http.StatusServiceUnavailable, "Approval audit could not be recorded.")
		return
	}
	if r.Context().Err() != nil || !plan.ExpiresAt.After(time.Now()) {
		api.Error(w, http.StatusConflict, "Worker repair approval expired or was cancelled.")
		return
	}
	dispatched = true
	state, err := h.worker.Workload(r.Context(), platform.WorkloadRequest{Action: "worker-repair"})
	if err != nil || !state.Verified {
		h.finish(w, r, event, plan.ID, http.StatusBadGateway, result{
			Status: "unverified", Error: "The rootless worker did not pass its Podman API check.",
		})
		return
	}
	now := time.Now().UTC()
	h.finish(w, r, event, plan.ID, http.StatusOK, result{Status: "verified", VerifiedAt: &now})
}
