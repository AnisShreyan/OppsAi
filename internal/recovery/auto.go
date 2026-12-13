package recovery

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"time"

	"github.com/AnisShreyan/OppsAi/internal/operations"
)

const autoCooldown = 15 * time.Minute

// RunAuto handles one fixed operation for explicitly configured units. Model
// availability, model responses and dashboard sessions cannot grant this policy.
func (h *Handler) RunAuto(ctx context.Context, db *sql.DB, units []string, audit func(context.Context, string, string, string) error) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		for _, unit := range units {
			if ctx.Err() != nil {
				return
			}
			if err := h.autoRestart(ctx, db, unit, audit); err != nil && ctx.Err() == nil {
				slog.Warn("automatic recovery could not proceed", "unit", unit, "error", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (h *Handler) autoRestart(ctx context.Context, db *sql.DB, unit string, audit func(context.Context, string, string, string) error) error {
	var incident string
	err := db.QueryRowContext(ctx, `SELECT id FROM incidents
		WHERE fingerprint=? AND resolved_at IS NULL
		AND NOT EXISTS (SELECT 1 FROM auto_restart_attempts WHERE incident_id=incidents.id OR (unit=? AND attempted_at>?))`,
		"service/"+unit, unit, time.Now().Add(-autoCooldown).Unix()).Scan(&incident)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	finish, err := h.approvals.Reserve(unit, time.Now())
	if errors.Is(err, operations.ErrBusy) {
		return nil
	}
	if err != nil {
		return err
	}
	dispatched := false
	defer func() { finish(time.Now(), dispatched) }()

	state, err := h.preflight(ctx, incident)
	if errors.Is(err, errOutside) || errors.Is(err, errChanged) || errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if state.Name != unit {
		return nil
	}
	now := time.Now()
	// Persist the single-use claim before dispatch, even if the daemon exits
	// before systemd reports the outcome. The SQL also rechecks incident state.
	claim, err := db.ExecContext(ctx, `INSERT INTO auto_restart_attempts (incident_id,unit,attempted_at)
		SELECT id,?,? FROM incidents WHERE id=? AND fingerprint=? AND resolved_at IS NULL
		AND NOT EXISTS (SELECT 1 FROM auto_restart_attempts WHERE incident_id=incidents.id OR (unit=? AND attempted_at>?))`,
		unit, now.Unix(), incident, "service/"+unit, unit, now.Add(-autoCooldown).Unix())
	if err != nil {
		return err
	}
	rows, err := claim.RowsAffected()
	if err != nil || rows == 0 {
		return err
	}
	target := incident + " " + unit
	const action = "recovery.auto_restart"
	if err := audit(ctx, action, target, "policy_approved"); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return audit(ctx, action, target, "approval_cancelled")
	}

	dispatched = true
	_, outcome := h.execute(ctx, unit)
	return audit(ctx, action, target, outcome.Status)
}
