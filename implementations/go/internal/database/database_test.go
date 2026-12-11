package database

import (
	"context"
	"database/sql"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/pressly/goose/v3"
)

func TestOpenConcurrentlyAndPersist(t *testing.T) {
	ctx := t.Context()
	dir := filepath.Join(t.TempDir(), "data")
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			db, err := Open(ctx, dir)
			if err != nil {
				t.Error(err)
				return
			}
			defer db.Close()
			var journal string
			if err := db.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&journal); err != nil || journal != "wal" {
				t.Errorf("journal_mode = %q, %v", journal, err)
			}
			var foreignKeys int
			if err := db.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&foreignKeys); err != nil || foreignKeys != 1 {
				t.Errorf("foreign_keys = %d, %v", foreignKeys, err)
			}
			var busyTimeout int
			if err := db.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&busyTimeout); err != nil || busyTimeout != 5000 {
				t.Errorf("busy_timeout = %d, %v", busyTimeout, err)
			}
		})
	}
	wg.Wait()
	db := openForTest(t, dir)
	if _, err := db.ExecContext(ctx, "INSERT INTO administrators (id, username, password_hash) VALUES (1, 'test', 'test-hash')"); err != nil {
		t.Fatal(err)
	}
	reopened := openForTest(t, dir)
	var count int
	if err := reopened.QueryRowContext(ctx, "SELECT count(*) FROM administrators").Scan(&count); err != nil || count != 1 {
		t.Fatalf("persisted administrator count = %d, %v", count, err)
	}
}

func TestRejectsPublicDataDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "public")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if db, err := Open(t.Context(), dir); err == nil {
		db.Close()
		t.Fatal("public data directory was accepted")
	}
}

func TestIdentityUpgradePreservesExistingSessionsAndGrantsAdministratorRole(t *testing.T) {
	ctx := t.Context()
	dir := filepath.Join(t.TempDir(), "data")
	db := openForTest(t, dir)
	migrations, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	provider, err := goose.NewProvider(goose.DialectSQLite3, db, migrations)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.DownTo(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO administrators (id, username, password_hash) VALUES (1, 'test-admin', 'test-hash')"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO sessions VALUES (zeroblob(32), 1, unixepoch() + 3600)"); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO auth_audit_events (action, outcome) VALUES ('login', 'succeeded')"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := openForTest(t, dir)
	var username, hash, role string
	var setupComplete int
	var discoverySources sql.NullString
	if err := reopened.QueryRowContext(ctx, `SELECT username, password_hash, role, setup_complete, discovery_sources FROM administrators
		JOIN sessions ON administrator_id = administrators.id WHERE digest = zeroblob(32)`).Scan(&username, &hash, &role, &setupComplete, &discoverySources); err != nil ||
		username != "test-admin" || hash != "test-hash" || role != "administrator" || setupComplete != 1 || discoverySources.Valid {
		t.Fatalf("existing identity, session, or administrator privileges were not preserved: %v", err)
	}
	var count int
	if err := reopened.QueryRowContext(ctx, "SELECT count(*) FROM auth_audit_events").Scan(&count); err != nil || count != 1 {
		t.Fatalf("expected to preserve the existing audit event, got count %d: %v", count, err)
	}
}

func openForTest(t testing.TB, dir string) *sql.DB {
	t.Helper()
	db, err := Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func BenchmarkSQLiteReadiness(b *testing.B) {
	db := openForTest(b, filepath.Join(b.TempDir(), "data"))
	ctx := context.Background()
	for b.Loop() {
		var one int
		if err := db.QueryRowContext(ctx, "SELECT 1").Scan(&one); err != nil {
			b.Fatal(err)
		}
	}
}
