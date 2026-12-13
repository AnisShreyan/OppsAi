package database

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestBackupIncludesLiveChangesAndPreservesDestination(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	source := filepath.Join(dir, "source.db")
	db, err := Open(source)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(ctx, "UPDATE settings SET dashboard_name='Test';"); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(dir, "backup")
	if err := os.Mkdir(nested, 0700); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(nested, "snapshot.db")
	if err := Backup(ctx, db, source, output); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(output); err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("backup permissions: %v %v", info, err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE settings SET dashboard_name='New';"); err != nil {
		t.Fatal(err)
	}
	if err := Backup(ctx, db, source, output); err == nil {
		t.Fatal("overwrote an existing snapshot")
	}
	snapshot, err := Open(output)
	if err != nil {
		t.Fatal(err)
	}
	defer snapshot.Close()
	var name string
	if err := snapshot.QueryRowContext(ctx, "SELECT dashboard_name FROM settings WHERE singleton=1").Scan(&name); err != nil || name != "Test" {
		t.Fatalf("snapshot value %q, %v", name, err)
	}
}
