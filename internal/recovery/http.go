package recovery

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/AnisShreyan/OppsAi/internal/api"
	"github.com/AnisShreyan/OppsAi/internal/operations"
	"github.com/AnisShreyan/OppsAi/internal/platform"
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
	manager      platform.ServiceManager
	readIncident func(context.Context, string) (string, bool, error)
	sessionID    func(*http.Request) (string, error)
	audit        func(*http.Request, string, string, string) error
	approvals    operations.Approvals
	slots        chan struct{}
}

func New(
	manager platform.ServiceManager,
	readIncident func(context.Context, string) (fingerprint string, active bool, err error),
	sessionID func(*http.Request) (string, error),
	audit func(*http.Request, string, string, string) error,
) *Handler {
	return &Handler{manager: manager, readIncident: readIncident, sessionID: sessionID, audit: audit, slots: make(chan struct{}, 4)}
}

func (h *Handler) Routes(r chi.Router) {
	r.Post("/incidents/{id}/recovery", h.plan)
	r.Post("/incidents/{id}/recovery/{planId}/approve", h.approve)
}

type planResponse struct {
	ID             string    `json:"id"`
	IncidentID     string    `json:"incidentId"`
	Service        string    `json:"service"`
	Action         string    `json:"action"`
	ObservedStatus string    `json:"observedStatus"`
	Evidence       string    `json:"evidence"`
	Risk           string    `json:"risk"`
	ExpiresAt      time.Time `json:"expiresAt"`
}

type result struct {
	Status         string     `json:"status"`
	Error          string     `json:"error,omitempty"`
	Service        string     `json:"service,omitempty"`
	ObservedStatus string     `json:"observedStatus,omitempty"`
	VerifiedAt     *time.Time `json:"verifiedAt,omitempty"`
}

func (h *Handler) plan(w http.ResponseWriter, r *http.Request) {
	var input struct{}
	if !api.Decode(w, r, &input) {
		return
	}
	session, incidentID, ok := h.authorizeRequest(w, r)
	if !ok || !h.enter(w) {
		return
	}
	defer func() { <-h.slots }()
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	state, err := h.failedService(ctx, incidentID)
	if err != nil {
		h.failure(w, err)
		return
	}
	issued, err := h.approvals.Issue(session, incidentID, state.Name, time.Now())
	if err != nil {
		h.failure(w, err)
		return
	}
	api.JSON(w, http.StatusOK, planResponse{
		ID: issued.ID, IncidentID: issued.IncidentID, Service: issued.Unit, Action: restart,
		ObservedStatus: state.Status, Evidence: "The management agent reported the allowlisted systemd unit as failed.",
		Risk:      "Restarting can interrupt requests or in-flight work. The check verifies that the unit has a running process after restart.",
		ExpiresAt: issued.ExpiresAt.UTC(),
	})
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

	preflight, stopPreflight := context.WithTimeout(r.Context(), 10*time.Second)
	state, err := h.failedService(preflight, plan.IncidentID)
	stopPreflight()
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
	if err := h.audit(r, "recovery.restart", target, "approved"); err != nil {
		api.Error(w, http.StatusServiceUnavailable, "approval audit could not be recorded")
		return
	}
	if r.Context().Err() != nil || !plan.ExpiresAt.After(time.Now()) {
		h.finish(w, r, target, http.StatusConflict, result{
			Status: "approval_cancelled", Error: "The approval expired or the request closed before restart.",
			Service: plan.Unit,
		})
		return
	}

	dispatched = true
	// A systemd job may continue after the browser closes. Continue the
	// bounded verification and audit once the approved command is dispatched.
	work, stopWork := context.WithTimeout(context.WithoutCancel(r.Context()), 35*time.Second)
	defer stopWork()
	change, stopChange := context.WithTimeout(work, 25*time.Second)
	err = h.manager.Change(change, plan.Unit, restart)
	stopChange()
	if err != nil {
		h.finish(w, r, target, http.StatusBadGateway, result{
			Status: "restart_unconfirmed", Error: "The restart was not confirmed. Check the service status.",
			Service: plan.Unit,
		})
		return
	}
	verify, stopVerify := context.WithTimeout(work, 8*time.Second)
	observed, verified := h.verify(verify, plan.Unit, time.Second)
	stopVerify()
	if !verified {
		h.finish(w, r, target, http.StatusConflict, result{
			Status: "unverified", Error: "The restart ran, but a stable active process could not be verified.",
			Service: plan.Unit, ObservedStatus: observed.Status,
		})
		return
	}
	now := time.Now().UTC()
	h.finish(w, r, target, http.StatusOK, result{
		Status: "verified", Service: plan.Unit, ObservedStatus: observed.Status, VerifiedAt: &now,
	})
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

func (h *Handler) failedService(ctx context.Context, id string) (platform.Service, error) {
	fingerprint, active, err := h.readIncident(ctx, id)
	if err != nil {
		return platform.Service{}, err
	}
	unit, isService := strings.CutPrefix(fingerprint, "service/")
	if !active || !isService || !unitName.MatchString(unit) {
		return platform.Service{}, errOutside
	}
	service, err := h.service(ctx, unit)
	if err != nil {
		return platform.Service{}, err
	}
	if !service.Manageable {
		return platform.Service{}, errOutside
	}
	if service.Status != "failed" {
		return platform.Service{}, errChanged
	}
	return service, nil
}

func (h *Handler) service(ctx context.Context, unit string) (platform.Service, error) {
	list, err := h.manager.List(ctx)
	if err != nil {
		return platform.Service{}, err
	}
	for _, service := range list {
		if service.Name == unit && service.Kind == "systemd" {
			return service, nil
		}
	}
	return platform.Service{}, errChanged
}

func (h *Handler) verify(ctx context.Context, unit string, interval time.Duration) (platform.Service, bool) {
	var last platform.Service
	for ctx.Err() == nil {
		service, err := h.service(ctx, unit)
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

func (h *Handler) finish(w http.ResponseWriter, r *http.Request, target string, code int, outcome result) {
	if err := h.audit(r, "recovery.restart", target, outcome.Status); err != nil {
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
