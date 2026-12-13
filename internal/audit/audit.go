package audit

import (
	"context"
	"database/sql"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

type Store struct{ DB *sql.DB }

type Entry struct {
	Action  string    `json:"action"`
	Target  string    `json:"target"`
	Outcome string    `json:"outcome"`
	At      time.Time `json:"at"`
}

func (s Store) Record(r *http.Request, action, target, outcome string) {
	if err := s.RecordChecked(r, action, target, outcome); err != nil {
		slog.Error("audit write failed", "action", action, "outcome", outcome)
	}
}

func (s Store) RecordChecked(r *http.Request, action, target, outcome string) error {
	return s.RecordContext(r.Context(), action, target, outcome)
}

func (s Store) RecordContext(parent context.Context, action, target, outcome string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 3*time.Second)
	defer cancel()
	if len(target) > 180 {
		target = strings.ToValidUTF8(target[:180], "")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err == nil {
		defer tx.Rollback()
		_, err = tx.ExecContext(ctx, "INSERT INTO audit (action,target,outcome,occurred_at) VALUES(?,?,?,?)", action, target, outcome, time.Now().Unix())
	}
	if err == nil {
		_, err = tx.ExecContext(ctx, "DELETE FROM audit WHERE id < (SELECT MAX(id)-9999 FROM audit)")
	}
	if err == nil {
		err = tx.Commit()
	}
	return err
}

func (s Store) List(ctx context.Context) ([]Entry, error) {
	result := []Entry{}
	rows, err := s.DB.QueryContext(ctx, "SELECT action,target,outcome,occurred_at FROM audit ORDER BY id DESC LIMIT 200")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var entry Entry
		var timestamp int64
		if err := rows.Scan(&entry.Action, &entry.Target, &entry.Outcome, &timestamp); err != nil {
			return nil, err
		}
		entry.At = time.Unix(timestamp, 0).UTC()
		result = append(result, entry)
	}
	return result, rows.Err()
}
