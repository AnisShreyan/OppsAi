package incidents

import (
	"context"
	"crypto/rand"
	"database/sql"
	"net/http"
	"strings"
	"time"

	"github.com/AnisShreyan/OppsAi/internal/api"
	"github.com/go-chi/chi/v5"
)

type Store struct{ DB *sql.DB }

type Incident struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Severity  string    `json:"severity"`
	Status    string    `json:"status"`
	Service   string    `json:"service,omitempty"`
	Summary   string    `json:"summary"`
	FirstSeen time.Time `json:"firstSeen"`
	LastSeen  time.Time `json:"lastSeen"`
}

type Observation struct {
	Key, Title, Severity, Summary string
	Active                        bool
}

func (s Store) Record(ctx context.Context, observations []Observation, now time.Time) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, observation := range observations {
		if err := Apply(ctx, tx, observation, now); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM incidents WHERE resolved_at < ?", now.AddDate(0, 0, -30).Unix()); err != nil {
		return err
	}
	return tx.Commit()
}

// Apply updates one observation in an existing transaction.
func Apply(ctx context.Context, tx *sql.Tx, observation Observation, now time.Time) error {
	if !observation.Active {
		_, err := tx.ExecContext(ctx, "UPDATE incidents SET resolved_at=? WHERE fingerprint=? AND resolved_at IS NULL", now.Unix(), observation.Key)
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO incidents (id,fingerprint,title,severity,summary,first_seen,last_seen) VALUES (?,?,?,?,?,?,?)
		ON CONFLICT(fingerprint) WHERE resolved_at IS NULL DO UPDATE SET
			title=excluded.title, severity=excluded.severity, summary=excluded.summary, last_seen=excluded.last_seen`,
		rand.Text(), observation.Key, observation.Title, observation.Severity, observation.Summary, now.Unix(), now.Unix())
	return err
}

// OpenServiceFailure records a failure already verified by the management agent.
func (s Store) OpenServiceFailure(ctx context.Context, unit string) (string, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	key := "service/" + unit
	err = Apply(ctx, tx, Observation{
		Key: key, Title: unit + " failed", Severity: "critical",
		Summary: "The management agent verified that the service is failed.", Active: true,
	}, time.Now())
	if err != nil {
		return "", err
	}
	var id string
	if err := tx.QueryRowContext(ctx, "SELECT id FROM incidents WHERE fingerprint=? AND resolved_at IS NULL", key).Scan(&id); err != nil {
		return "", err
	}
	return id, tx.Commit()
}

func (s Store) Count(ctx context.Context) *int {
	var count int
	if err := s.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM incidents WHERE resolved_at IS NULL").Scan(&count); err != nil {
		return nil
	}
	return &count
}

func (s Store) Fingerprint(ctx context.Context, id string) (fingerprint string, active bool, err error) {
	err = s.DB.QueryRowContext(ctx, "SELECT fingerprint,resolved_at IS NULL FROM incidents WHERE id=?", id).Scan(&fingerprint, &active)
	return
}

func (s Store) Routes(router chi.Router) { router.Get("/incidents", s.list) }

func (s Store) list(w http.ResponseWriter, r *http.Request) {
	rows, err := s.DB.QueryContext(r.Context(), "SELECT id,title,severity,summary,first_seen,last_seen,resolved_at,fingerprint FROM incidents ORDER BY resolved_at IS NOT NULL,last_seen DESC LIMIT 200")
	if err != nil {
		api.Error(w, http.StatusInternalServerError, "could not list incidents")
		return
	}
	defer rows.Close()
	incidents := []Incident{}
	for rows.Next() {
		var incident Incident
		var first, last int64
		var resolved sql.NullInt64
		var fingerprint string
		if err := rows.Scan(&incident.ID, &incident.Title, &incident.Severity, &incident.Summary, &first, &last, &resolved, &fingerprint); err != nil {
			api.Error(w, http.StatusInternalServerError, "could not read incident")
			return
		}
		incident.FirstSeen, incident.LastSeen = time.Unix(first, 0).UTC(), time.Unix(last, 0).UTC()
		if service, ok := strings.CutPrefix(fingerprint, "service/"); ok {
			incident.Service = service
		}
		incident.Status = "active"
		if resolved.Valid {
			incident.Status = "resolved"
		}
		incidents = append(incidents, incident)
	}
	if err := rows.Err(); err != nil {
		api.Error(w, http.StatusInternalServerError, "could not list incidents")
		return
	}
	api.JSON(w, http.StatusOK, incidents)
}
