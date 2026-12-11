package auth

import (
	"crypto/rand"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AnisShreyan/OppsAi/implementations/go/internal/database"
	"github.com/AnisShreyan/OppsAi/implementations/go/internal/database/queries"
)

func TestResetPassword(t *testing.T) {
	const username = "test-admin"
	const original = "disposable-original-password"
	const replacement = "disposable-replacement-password"
	ctx := t.Context()
	dir := filepath.Join(t.TempDir(), "data")
	serverDB, err := database.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer serverDB.Close()
	operatorDB, err := database.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer operatorDB.Close()
	server, operator := New(serverDB), New(operatorDB)

	if err := operator.ResetPassword(ctx, replacement); !errors.Is(err, ErrSetupRequired) {
		t.Fatalf("reset before setup returned %v", err)
	}
	token, err := server.IssueSetupToken(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := server.CreateAdministrator(ctx, token, username, original); err != nil {
		t.Fatal(err)
	}
	oldHash, err := server.store.AdministratorPasswordHash(ctx, username)
	if err != nil {
		t.Fatal(err)
	}

	var sessions []string
	for range 2 {
		token, err := server.Login(ctx, username, original)
		if err != nil {
			t.Fatal(err)
		}
		sessions = append(sessions, token)
	}

	for _, password := range []string{"too short", strings.Repeat("é", 129), original + "\xff"} {
		if err := operator.ResetPassword(ctx, password); !errors.Is(err, ErrInvalidPassword) {
			t.Fatalf("reset with invalid password returned %v", err)
		}
	}

	// Force the second write to fail after the password update succeeds.
	if _, err := operatorDB.ExecContext(ctx, `
		CREATE TRIGGER fail_session_delete BEFORE DELETE ON sessions
		BEGIN
		  SELECT RAISE(ABORT, 'session deletion failed');
		END`); err != nil {
		t.Fatal(err)
	}
	if err := operator.ResetPassword(ctx, replacement); err == nil || !strings.Contains(err.Error(), "session deletion failed") {
		t.Fatalf("reset with forced session deletion failure returned %v", err)
	}
	if _, err := operatorDB.ExecContext(ctx, "DROP TRIGGER fail_session_delete"); err != nil {
		t.Fatal(err)
	}
	currentHash, err := server.store.AdministratorPasswordHash(ctx, username)
	if err != nil || currentHash != oldHash {
		t.Fatalf("failed reset changed the stored password hash or read failed: %v", err)
	}
	for _, token := range sessions {
		if _, err := server.Session(ctx, token); err != nil {
			t.Fatalf("failed reset revoked a session: %v", err)
		}
	}

	type loginResult struct {
		token string
		err   error
	}
	concurrent := make(chan loginResult, 1)
	go func() {
		token, err := server.Login(ctx, username, original)
		concurrent <- loginResult{token: token, err: err}
	}()
	resetErr := operator.ResetPassword(ctx, replacement)
	overlap := <-concurrent
	if resetErr != nil {
		t.Fatal(resetErr)
	}
	if overlap.err == nil {
		sessions = append(sessions, overlap.token)
	} else if !errors.Is(overlap.err, ErrInvalidCredentials) {
		t.Fatalf("concurrent login returned %v", overlap.err)
	}
	for _, token := range sessions {
		if _, err := server.Session(ctx, token); !errors.Is(err, ErrInvalidSession) {
			t.Fatalf("revoked session returned %v", err)
		}
	}
	// Exercise the exact stale-hash interleaving regardless of goroutine scheduling.
	rows, err := server.store.CreateSession(ctx, queries.CreateSessionParams{
		Digest: digest(rand.Text()), ExpiresAt: time.Now().Add(SessionLifetime).Unix(), PasswordHash: oldHash,
	})
	if err != nil || rows != 0 {
		t.Fatalf("session write based on stale verification inserted %d rows: %v", rows, err)
	}
	if _, err := server.Login(ctx, username, original); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("old password login returned %v", err)
	}
	newSession, err := server.Login(ctx, username, replacement)
	if err != nil {
		t.Fatalf("new password login returned %v", err)
	}
	if got, err := server.Session(ctx, newSession); err != nil || got.Username != username {
		t.Fatalf("new session returned %v, %v", got, err)
	}

	// A password change may have read the old hash before a reset, even
	// though another session has since signed in with the new password.
	newHash, err := server.store.AdministratorPasswordHash(ctx, username)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, hash, session string
	}{
		{"stale verified hash", oldHash, newSession},
		{"revoked session", newHash, sessions[0]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows, err := operator.store.ChangeAdministratorPassword(ctx, queries.ChangeAdministratorPasswordParams{
				CurrentHash: tc.hash, NewHash: oldHash, Role: string(Administrator), Digest: digest(tc.session), Now: time.Now().Unix(),
			})
			if rows != 0 || err != nil {
				t.Fatalf("conditional password update affected %d rows: %v", rows, err)
			}
		})
	}

	if _, err := operatorDB.ExecContext(ctx, "UPDATE administrators SET role = 'viewer' WHERE id = 1"); err != nil {
		t.Fatal(err)
	}
	if err := server.ChangePassword(ctx, newSession, replacement, original); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("viewer password change returned %v", err)
	}
	rows, err = operator.store.ChangeAdministratorPassword(ctx, queries.ChangeAdministratorPasswordParams{
		CurrentHash: newHash, NewHash: oldHash, Role: string(Administrator),
		Digest: digest(newSession), Now: time.Now().Unix(),
	})
	if rows != 0 || err != nil {
		t.Fatalf("password update after role change affected %d rows: %v", rows, err)
	}
}
