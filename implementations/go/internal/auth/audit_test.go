package auth

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AnisShreyan/OppsAi/implementations/go/internal/database"
)

func TestAuthAuditEventsPersistWithoutSecrets(t *testing.T) {
	ctx := t.Context()
	start := time.Now().Unix()
	dir := filepath.Join(t.TempDir(), "data")
	db, err := database.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	service := New(db)
	const (
		username    = "audit-test-admin"
		original    = "disposable-audit-original"
		replacement = "disposable-audit-replacement"
		reset       = "disposable-audit-reset"
	)
	setupToken, err := service.IssueSetupToken(ctx)
	if err != nil {
		t.Fatal(err)
	}
	wrongToken := rand.Text()
	if err := service.CreateAdministrator(ctx, wrongToken, username, original); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong setup token returned %v", err)
	}
	if err := service.CreateAdministrator(ctx, setupToken, username, original); err != nil {
		t.Fatal(err)
	}
	if _, err := service.IssueSetupToken(ctx); !errors.Is(err, ErrSetupComplete) {
		t.Fatalf("setup token issue after setup returned %v", err)
	}
	if _, err := service.Login(ctx, setupToken, original); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("token supplied as username returned %v", err)
	}
	session, err := service.Login(ctx, username, original)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.Logout(ctx, session); err != nil {
		t.Fatal(err)
	}
	if err := service.Logout(ctx, session); err != nil {
		t.Fatal(err)
	}
	active, err := service.Login(ctx, username, original)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.ChangePassword(ctx, active, wrongToken, replacement); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong current password returned %v", err)
	}
	if err := service.ChangePassword(ctx, active, original, replacement); err != nil {
		t.Fatal(err)
	}
	if err := service.ResetPassword(ctx, "short"); !errors.Is(err, ErrInvalidPassword) {
		t.Fatalf("invalid replacement returned %v", err)
	}
	if err := service.ResetPassword(ctx, reset); err != nil {
		t.Fatal(err)
	}

	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := database.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	rows, err := reopened.QueryContext(ctx, "SELECT * FROM auth_audit_events ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()

	type event struct{ action, outcome, reason string }
	var got []event
	for rows.Next() {
		var id, occurredAt int64
		var action, outcome string
		var reason sql.NullString
		if err := rows.Scan(&id, &occurredAt, &action, &outcome, &reason); err != nil {
			t.Fatal(err)
		}
		if id != int64(len(got)+1) || occurredAt < start || occurredAt > time.Now().Unix() {
			t.Fatal("invalid sequence or timestamp")
		}
		for _, secret := range []string{username, original, replacement, reset, setupToken, wrongToken, session, active} {
			if strings.Contains(action+" "+outcome+" "+reason.String, secret) {
				t.Fatal("authentication input found in audit row")
			}
		}
		got = append(got, event{action, outcome, reason.String})
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	want := []event{
		{"setup_token_issue", "succeeded", ""},
		{"administrator_setup", "denied", "invalid_credentials"},
		{"administrator_setup", "succeeded", ""},
		{"setup_token_issue", "denied", "setup_complete"},
		{"login", "denied", "invalid_credentials"},
		{"login", "succeeded", ""},
		{"logout", "succeeded", ""},
		{"login", "succeeded", ""},
		{"password_change", "denied", "invalid_credentials"},
		{"password_change", "succeeded", ""},
		{"password_reset", "denied", "invalid_input"},
		{"password_reset", "succeeded", ""},
	}
	if !slices.Equal(got, want) {
		t.Fatal("persisted audit events did not match the authentication outcomes")
	}
}

func TestAuthAuditFailureRollsBackAuthenticationChanges(t *testing.T) {
	ctx := t.Context()
	db, err := database.Open(ctx, filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	service := New(db)
	const (
		username    = "audit-rollback-admin"
		password    = "disposable-rollback-original"
		replacement = "disposable-rollback-replacement"
	)
	setupToken, err := service.IssueSetupToken(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TRIGGER reject_auth_audit BEFORE INSERT ON auth_audit_events
		BEGIN SELECT RAISE(ABORT, 'audit write failed'); END`); err != nil {
		t.Fatal(err)
	}
	assertAuditFailure := func(err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), "persist authentication audit event") {
			t.Fatalf("expected an audit write failure, got %v", err)
		}
	}
	assertAuditFailure(service.CreateAdministrator(ctx, setupToken, username, password))
	if required, err := service.SetupRequired(ctx); err != nil || !required {
		t.Fatalf("failed audit write committed setup: required %v, error %v", required, err)
	}
	if _, err := db.ExecContext(ctx, "DROP TRIGGER reject_auth_audit"); err != nil {
		t.Fatal(err)
	}
	// A failed audit write must leave the original setup token usable.
	if err := service.CreateAdministrator(ctx, setupToken, username, password); err != nil {
		t.Fatal(err)
	}
	session, err := service.Login(ctx, username, password)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TRIGGER reject_auth_audit BEFORE INSERT ON auth_audit_events
		BEGIN SELECT RAISE(ABORT, 'audit write failed'); END`); err != nil {
		t.Fatal(err)
	}

	issued, err := service.Login(ctx, username, password)
	assertAuditFailure(err)
	if issued != "" {
		t.Fatal("unaudited login issued a token")
	}
	assertAuditFailure(service.Logout(ctx, session))
	assertAuditFailure(service.ChangePassword(ctx, session, password, replacement))
	assertAuditFailure(service.ResetPassword(ctx, replacement))

	var count int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM sessions").Scan(&count); err != nil || count != 1 {
		t.Fatalf("expected one session after rollback, got %d: %v", count, err)
	}
	if _, err := service.Session(ctx, session); err != nil {
		t.Fatal("audit failure revoked the original session")
	}
	hash, err := service.store.AdministratorPasswordHash(ctx, username)
	if err != nil || !verify(password, hash) || verify(replacement, hash) {
		t.Fatal("audit failure changed the password")
	}
}
