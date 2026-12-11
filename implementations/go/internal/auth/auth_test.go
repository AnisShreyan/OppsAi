package auth

import (
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/AnisShreyan/OppsAi/implementations/go/internal/database"
)

func TestSingleAdministratorAcrossDatabaseConnections(t *testing.T) {
	ctx := t.Context()
	dir := filepath.Join(t.TempDir(), "data")
	first, err := database.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, err := database.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()

	service := New(first)
	old, err := service.IssueSetupToken(ctx)
	if err != nil {
		t.Fatal(err)
	}
	token, err := service.IssueSetupToken(ctx)
	if err != nil {
		t.Fatal(err)
	}
	password := "disposable-test-password"
	if err := service.CreateAdministrator(ctx, old, "local-admin", password); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("rotated token returned %v", err)
	}
	if _, err := first.ExecContext(ctx, "UPDATE setup_token SET expires_at = ?", time.Now().Add(-time.Minute).Unix()); err != nil {
		t.Fatal(err)
	}
	if err := service.CreateAdministrator(ctx, token, "local-admin", password); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("expired token returned %v", err)
	}
	token, err = service.IssueSetupToken(ctx)
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for _, s := range []*Service{service, New(second)} {
		wg.Go(func() {
			results <- s.CreateAdministrator(ctx, token, "local-admin", password)
		})
	}
	wg.Wait()
	close(results)
	successes := 0
	for err := range results {
		if err == nil {
			successes++
		} else if !errors.Is(err, ErrInvalidCredentials) {
			t.Errorf("concurrent setup failed unexpectedly: %v", err)
		}
	}
	if successes != 1 {
		t.Fatalf("successes = %d, want 1", successes)
	}
	if _, err := service.IssueSetupToken(ctx); !errors.Is(err, ErrSetupComplete) {
		t.Fatal("issued a token after administrator setup")
	}
	stored, err := service.store.AdministratorPasswordHash(ctx, "local-admin")
	if err != nil || stored == password || !verify(password, stored) {
		t.Fatal("password hash could not be verified")
	}

	session, err := service.Login(ctx, "local-admin", password)
	if err != nil {
		t.Fatal(err)
	}
	if principal, err := service.Session(ctx, session); err != nil || principal.Username != "local-admin" || principal.Role != Administrator {
		t.Fatal("valid session was rejected")
	}
	if _, err := first.ExecContext(ctx, "UPDATE sessions SET expires_at = ?", time.Now().Add(-time.Minute).Unix()); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Session(ctx, session); !errors.Is(err, ErrInvalidSession) {
		t.Fatal("expired session was accepted")
	}
}
