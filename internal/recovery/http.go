package recovery

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/AnisShreyan/OppsAi/internal/ai"
	"github.com/AnisShreyan/OppsAi/internal/api"
	"github.com/AnisShreyan/OppsAi/internal/operations"
	"github.com/AnisShreyan/OppsAi/internal/platform"
	"github.com/AnisShreyan/OppsAi/internal/rag"
	"github.com/go-chi/chi/v5"
)

const restart = "restart"

var (
	identifier = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	unitName   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.@-]{0,118}\.service$`)
	errOutside = errors.New("restart plans require an active incident for an allowlisted systemd service")
	errChanged = errors.New("the service no longer reports a failed state")
)

type Handler struct {
	manager          platform.RecoveryManager
	serviceManager   platform.ServiceManager
	worker           platform.WorkloadManager
	db               *sql.DB
	catalog          []CatalogRepair
	readLogs         func(context.Context, string) (string, error)
	diagnose         func(context.Context, string, map[string]any, string, string) (string, error)
	openIncident     func(context.Context, string) (string, error)
	readIncident     func(context.Context, string) (string, bool, error)
	inventory        func(context.Context) ([]platform.InventoryItem, error)
	projectRAG       func(context.Context, string, string) ([]rag.Chunk, error)
	workloadRun      func(context.Context, string, string, string, string) (platform.WorkloadResult, string, error)
	embeddingAddress string
	embeddingModel   string
	sessionID        func(*http.Request) (string, error)
	audit            func(*http.Request, string, string, string) error
	approvals        operations.Approvals
	processMu        sync.Mutex
	processPlans     map[string]processPlanMeta
	slots            chan struct{}
}

func New(
	manager platform.RecoveryManager,
	readIncident func(context.Context, string) (fingerprint string, active bool, err error),
	sessionID func(*http.Request) (string, error),
	audit func(*http.Request, string, string, string) error,
) *Handler {
	return &Handler{manager: manager, readIncident: readIncident, sessionID: sessionID, audit: audit, slots: make(chan struct{}, 4)}
}

func (h *Handler) Routes(r chi.Router) {
	r.Post("/incidents/{id}/recovery", h.plan)
	r.Post("/recovery/podman-worker", h.planWorker)
	r.Post("/recovery/podman-worker/{planId}/approve", h.approveWorker)
	r.Get("/recovery/process/rag", h.processRAGHandler)
	r.Post("/recovery/process/diagnose", h.diagnoseProcess)
	r.Post("/recovery/process/{planId}/approve", h.approveProcess)
	r.Post("/services/{unit}/recovery-incident", h.prepareIncident)
	r.Post("/incidents/{id}/recovery/{planId}/approve", h.approve)
}

func (h *Handler) SetDB(db *sql.DB)                        { h.db = db }
func (h *Handler) SetServiceManager(m platform.ServiceManager) { h.serviceManager = m }
func (h *Handler) SetInventory(fn func(context.Context) ([]platform.InventoryItem, error)) {
	h.inventory = fn
}
func (h *Handler) SetProjectRAG(fn func(context.Context, string, string) ([]rag.Chunk, error)) {
	h.projectRAG = fn
}
func (h *Handler) SetWorkloadRunner(fn func(context.Context, string, string, string, string) (platform.WorkloadResult, string, error)) {
	h.workloadRun = fn
}
func (h *Handler) SetEmbedding(address, model string) {
	h.embeddingAddress = address
	h.embeddingModel = model
}

// SetIncidentOpener records a freshly observed service failure.
func (h *Handler) SetIncidentOpener(open func(context.Context, string) (string, error)) {
	h.openIncident = open
}

func (h *Handler) prepareIncident(w http.ResponseWriter, r *http.Request) {
	if h.manager == nil || h.sessionID == nil || h.openIncident == nil {
		api.Error(w, http.StatusNotImplemented, "service recovery is unavailable")
		return
	}
	if session, err := h.sessionID(r); err != nil || session == "" {
		api.Error(w, http.StatusUnauthorized, "an active session is required")
		return
	}
	if !h.enter(w) {
		return
	}
	defer func() { <-h.slots }()
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	unit := chi.URLParam(r, "unit")
	if _, err := h.inspectFailedUnit(ctx, unit); err != nil {
		h.failure(w, err)
		return
	}
	id, err := h.openIncident(ctx, unit)
	if err != nil {
		h.failure(w, err)
		return
	}
	api.JSON(w, http.StatusOK, map[string]string{"id": id, "service": unit})
}

type planResponse struct {
	ID             string         `json:"id,omitempty"`
	IncidentID     string         `json:"incidentId"`
	Service        string         `json:"service"`
	Action         string         `json:"action"`
	ObservedStatus string         `json:"observedStatus"`
	Evidence       string         `json:"evidence"`
	Risk           string         `json:"risk"`
	ExpiresAt      *time.Time     `json:"expiresAt,omitempty"`
	Diagnosis      string         `json:"diagnosis,omitempty"`
	LogEvidence    string         `json:"logEvidence,omitempty"`
	Repair         *CatalogRepair `json:"repair,omitempty"`
	LogStatus      string         `json:"logStatus,omitempty"`
}

type result struct {
	Status         string     `json:"status"`
	Error          string     `json:"error,omitempty"`
	Service        string     `json:"service,omitempty"`
	ObservedStatus string     `json:"observedStatus,omitempty"`
	VerifiedAt     *time.Time `json:"verifiedAt,omitempty"`
}

func (h *Handler) plan(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Diagnose bool   `json:"diagnose"`
		LogQuery string `json:"logQuery"`
		Model    string `json:"model"`
		Effort   string `json:"effort"`
	}
	if !api.Decode(w, r, &input) {
		return
	}
	if len(input.LogQuery) > 512 {
		api.Error(w, http.StatusBadRequest, "Log filter exceeds 512 bytes.")
		return
	}
	if !ai.ValidModel(input.Model) || !ai.ValidEffort(input.Effort) {
		api.Error(w, http.StatusBadRequest, "Invalid Codex model or reasoning effort.")
		return
	}
	session, incidentID, ok := h.authorizeRequest(w, r)
	if !ok || !h.enter(w) {
		return
	}
	defer func() { <-h.slots }()
	state, err := h.preflight(r.Context(), incidentID)
	if err != nil {
		h.failure(w, err)
		return
	}
	response := planResponse{
		IncidentID: incidentID, Service: state.Name, Action: restart,
		ObservedStatus: state.Status,
		Evidence:       "The management agent reported the allowlisted systemd unit as failed.",
		Risk:           "Restarting can interrupt requests or in-flight work. Verification checks for a stable running process.",
	}
	repair := 0
	if input.Diagnose {
		if h.diagnose == nil {
			api.Error(w, http.StatusServiceUnavailable, "AI diagnosis is unavailable")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
		defer cancel()
		logs, logStatus := h.serviceLogEvidence(ctx, state.Name, input.LogQuery)
		response.LogEvidence, response.LogStatus = logs, logStatus
		suggestion, err := h.diagnoseService(ctx, state, logs, logStatus, input.Model, input.Effort)
		if err != nil {
			api.Error(w, http.StatusBadGateway, "AI diagnosis could not complete. A manual restart plan is available.")
			return
		}
		response.Diagnosis = suggestion.Diagnosis
		response.Action = suggestion.Action
		repair = h.matchRepair(state.Name, logs)
		if repair > 0 {
			entry := h.catalog[repair-1]
			response.Repair = &entry
			response.Action = "repair"
			response.Risk = "Runs the configured repair as the OppsAi dashboard account after confirming the original fault."
		}
		if response.Action == "observe" {
			response.Risk = ""
			api.JSON(w, http.StatusOK, response)
			return
		}
		// Inference may outlast the original observation or session.
		current, err := h.preflight(r.Context(), incidentID)
		if err != nil {
			h.failure(w, err)
			return
		}
		if current != state {
			h.failure(w, operations.ErrStale)
			return
		}
		currentSession, err := h.sessionID(r)
		if err != nil || currentSession != session {
			api.Error(w, http.StatusUnauthorized, "the originating session expired")
			return
		}
	}
	issued, err := h.approvals.IssueRepair(session, incidentID, state.Name, time.Now(), repair)
	if err != nil {
		h.failure(w, err)
		return
	}
	expires := issued.ExpiresAt.UTC()
	response.ID, response.ExpiresAt = issued.ID, &expires
	api.JSON(w, http.StatusOK, response)
}

func (h *Handler) approve(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Confirmed bool `json:"confirmed"`
	}
	if !api.Decode(w, r, &input) {
		return
	}
	if !input.Confirmed {
		api.Error(w, http.StatusBadRequest, "explicit confirmation is required")
		return
	}
	sessionID, incidentID, ok := h.authorizeRequest(w, r)
	if !ok {
		return
	}
	planID := chi.URLParam(r, "planId")
	if !identifier.MatchString(planID) {
		h.failure(w, operations.ErrStale)
		return
	}
	if !h.enter(w) {
		return
	}
	defer func() { <-h.slots }()
	plan, finish, err := h.approvals.Claim(planID, sessionID, incidentID, time.Now())
	if err != nil {
		h.failure(w, err)
		return
	}
	dispatched := false
	defer func() { finish(time.Now(), dispatched) }()

	state, err := h.preflight(r.Context(), plan.IncidentID)
	if err != nil {
		h.failure(w, err)
		return
	}
	if state.Name != plan.Unit || !plan.ExpiresAt.After(time.Now()) {
		h.failure(w, operations.ErrStale)
		return
	}
	currentID, err := h.sessionID(r)
	if err != nil || currentID != plan.SessionID {
		api.Error(w, http.StatusUnauthorized, "the originating session expired")
		return
	}
	target := plan.ID + " " + plan.Unit
	event := "recovery.restart"
	if plan.Repair > 0 {
		event = "recovery.catalog"
	}
	if err := h.audit(r, event, target, "approved"); err != nil {
		api.Error(w, http.StatusServiceUnavailable, "approval audit could not be recorded")
		return
	}
	if r.Context().Err() != nil || !plan.ExpiresAt.After(time.Now()) {
		h.finish(w, r, event, target, http.StatusConflict, result{
			Status: "approval_cancelled", Error: "The approval expired or the request closed before recovery.",
			Service: plan.Unit,
		})
		return
	}

	dispatched = true
	var code int
	var outcome result
	if plan.Repair > 0 {
		code, outcome = h.executeCatalog(r.Context(), plan.Unit, h.catalog[plan.Repair-1])
	} else {
		code, outcome = h.execute(r.Context(), plan.Unit)
	}
	h.finish(w, r, event, target, code, outcome)
}

func (h *Handler) execute(ctx context.Context, unit string) (int, result) {
	// Once dispatched, a systemd job may outlive the request. Bound verification independently.
	work, stopWork := context.WithTimeout(context.WithoutCancel(ctx), 35*time.Second)
	defer stopWork()
	change, stopChange := context.WithTimeout(work, 25*time.Second)
	err := h.manager.RestartFailedService(change, unit)
	stopChange()
	if err != nil {
		return http.StatusBadGateway, result{
			Status: "restart_unconfirmed", Error: "The restart was not confirmed. Check the service status.",
			Service: unit,
		}
	}
	verify, stopVerify := context.WithTimeout(work, 8*time.Second)
	observed, verified := h.verify(verify, unit, time.Second)
	stopVerify()
	if !verified {
		return http.StatusConflict, result{
			Status: "unverified", Error: "The restart ran, but a stable active process could not be verified.",
			Service: unit, ObservedStatus: observed.Status,
		}
	}
	now := time.Now().UTC()
	return http.StatusOK, result{
		Status: "verified", Service: unit, ObservedStatus: observed.Status, VerifiedAt: &now,
	}
}

func (h *Handler) authorizeRequest(w http.ResponseWriter, r *http.Request) (session, incident string, ok bool) {
	if h.manager == nil || h.readIncident == nil || h.sessionID == nil || h.audit == nil {
		api.Error(w, http.StatusNotImplemented, "approval-required restart is unavailable")
		return "", "", false
	}
	session, err := h.sessionID(r)
	if err != nil || session == "" {
		api.Error(w, http.StatusUnauthorized, "an active session is required")
		return "", "", false
	}
	incident = chi.URLParam(r, "id")
	if !identifier.MatchString(incident) {
		api.Error(w, http.StatusNotFound, "incident not found")
		return "", "", false
	}
	return session, incident, true
}

func (h *Handler) enter(w http.ResponseWriter) bool {
	select {
	case h.slots <- struct{}{}:
		return true
	default:
		h.failure(w, operations.ErrBusy)
		return false
	}
}

func (h *Handler) preflight(parent context.Context, id string) (platform.ServiceDiagnostic, error) {
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	fingerprint, active, err := h.readIncident(ctx, id)
	if err != nil {
		return platform.ServiceDiagnostic{}, err
	}
	unit, isService := strings.CutPrefix(fingerprint, "service/")
	if !active || !isService || !unitName.MatchString(unit) {
		return platform.ServiceDiagnostic{}, errOutside
	}
	return h.inspectFailedUnit(ctx, unit)
}

func (h *Handler) inspectFailedUnit(ctx context.Context, unit string) (platform.ServiceDiagnostic, error) {
	if !unitName.MatchString(unit) {
		return platform.ServiceDiagnostic{}, errOutside
	}
	service, err := h.manager.InspectService(ctx, unit)
	if errors.Is(err, platform.ErrServiceNotManageable) {
		return platform.ServiceDiagnostic{}, errOutside
	}
	if err != nil {
		return platform.ServiceDiagnostic{}, err
	}
	if !service.Manageable || service.Name != unit || service.Kind != "systemd" {
		return platform.ServiceDiagnostic{}, errOutside
	}
	if service.Status != "failed" {
		return platform.ServiceDiagnostic{}, errChanged
	}
	return service, nil
}

func (h *Handler) verify(ctx context.Context, unit string, interval time.Duration) (platform.Service, bool) {
	var last platform.Service
	for ctx.Err() == nil {
		diagnostic, err := h.manager.InspectService(ctx, unit)
		service := diagnostic.Service
		if err == nil {
			if ctx.Err() == nil && running(service) && running(last) && last.PID == service.PID {
				return service, true
			}
			last = service
		} else {
			last = platform.Service{}
		}
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
		case <-timer.C:
		}
		timer.Stop()
	}
	return last, false
}

func running(service platform.Service) bool {
	return service.PID > 0 && (service.Status == "active" || service.Status == "running")
}

func (h *Handler) finish(w http.ResponseWriter, r *http.Request, event, target string, code int, outcome result) {
	if err := h.audit(r, event, target, outcome.Status); err != nil {
		outcome.Error = "The restart outcome could not be written to the audit log. Check the service status."
		outcome.Status = "audit_failed"
		outcome.VerifiedAt = nil
		code = http.StatusServiceUnavailable
	}
	api.JSON(w, code, outcome)
}

func (h *Handler) failure(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		api.Error(w, http.StatusNotFound, "incident not found")
	case errors.Is(err, errOutside):
		api.Error(w, http.StatusForbidden, err.Error())
	case errors.Is(err, errChanged), errors.Is(err, operations.ErrStale):
		api.Error(w, http.StatusConflict, err.Error())
	case errors.Is(err, operations.ErrBusy):
		api.Error(w, http.StatusTooManyRequests, err.Error())
	default:
		api.Error(w, http.StatusServiceUnavailable, "incident or service status could not be checked")
	}
}
