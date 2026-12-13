package database

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
)

func Backup(ctx context.Context, db *sql.DB, source, destination string) error {
	base, parent := filepath.Dir(source), filepath.Dir(destination)
	if !filepath.IsAbs(destination) || filepath.Clean(destination) != destination ||
		(parent != base && filepath.Dir(parent) != base) || destination == source {
		return errors.New("backup output must be a new absolute path in the database directory")
	}
	if parent != base {
		info, err := os.Lstat(parent)
		if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
			return errors.New("backup subdirectory must be a private directory with mode 0700")
		}
	}
	dir, err := os.MkdirTemp(parent, ".backup-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	temporary := filepath.Join(dir, "snapshot.db")
	uri := url.URL{Scheme: "file", Path: temporary}
	if _, err := db.ExecContext(ctx, "VACUUM INTO ?", uri.String()); err != nil {
		return err
	}
	if err := os.Chmod(temporary, 0600); err != nil {
		return err
	}
	file, err := os.Open(temporary)
	if err != nil {
		return err
	}
	err = file.Sync()
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err := os.Link(temporary, destination); err != nil {
		return err
	}
	directory, err := os.Open(parent)
	if err != nil {
		return err
	}
	defer directory.Close()
	return directory.Sync()
}
