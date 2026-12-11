package auth

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/AnisShreyan/OppsAi/implementations/go/internal/database/queries"
)

type auditAction string

const (
	auditSetupTokenIssue    auditAction = "setup_token_issue"
	auditAdministratorSetup auditAction = "administrator_setup"
	auditLogin              auditAction = "login"
	auditLogout             auditAction = "logout"
	auditPasswordChange     auditAction = "password_change"
	auditPasswordReset      auditAction = "password_reset"
)

// Expected denials must be returned before changing state. Unexpected errors
// leave the transaction uncommitted, as does a failure to persist the event.
func (s *Service) withAuthAudit(ctx context.Context, action auditAction, mutate func(*queries.Queries) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := s.store.WithTx(tx)
	result := mutate(q)
	if err := insertAuthAuditEvent(ctx, q, action, result); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return result
}

func (s *Service) auditDenial(ctx context.Context, action auditAction, denial error) error {
	if err := insertAuthAuditEvent(ctx, s.store, action, denial); err != nil {
		return err
	}
	return denial
}

func insertAuthAuditEvent(ctx context.Context, q *queries.Queries, action auditAction, result error) error {
	var reason string
	switch result {
	case nil:
	case ErrInvalidCredentials:
		reason = "invalid_credentials"
	case ErrInvalidInput, ErrInvalidPassword:
		reason = "invalid_input"
	case ErrInvalidSession:
		reason = "invalid_session"
	case ErrSetupComplete:
		reason = "setup_complete"
	case ErrSetupRequired:
		reason = "setup_required"
	default:
		return result
	}
	outcome := "succeeded"
	if reason != "" {
		outcome = "denied"
	}
	if err := q.InsertAuthAuditEvent(ctx, queries.InsertAuthAuditEventParams{
		Action: string(action), Outcome: outcome,
		Reason: sql.NullString{String: reason, Valid: reason != ""},
	}); err != nil {
		return fmt.Errorf("persist authentication audit event: %w", err)
	}
	return nil
}
