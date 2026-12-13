package monitoring

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/AnisShreyan/OppsAi/internal/api"
	"github.com/AnisShreyan/OppsAi/internal/audit"
	"github.com/AnisShreyan/OppsAi/internal/incidents"
	"github.com/go-chi/chi/v5"
)

const maxHTTPChecks = 32

var healthPath = regexp.MustCompile(`^/[a-zA-Z0-9._~/-]{0,239}$`)
var errCheckLimit = errors.New("at most 32 project health checks can be enabled")

type HTTPChecks struct {
	db       *sql.DB
	audit    audit.Store
	client   *http.Client
	excluded map[int]bool
}

type checkConfig struct {
	Port int    `json:"port"`
	Path string `json:"path"`
}

type checkStatus struct {
	Enabled    bool       `json:"enabled"`
	Status     string     `json:"status"`
	Port       int        `json:"port,omitempty"`
	Path       string     `json:"path,omitempty"`
	HTTPStatus int        `json:"httpStatus,omitempty"`
	CheckedAt  *time.Time `json:"checkedAt,omitempty"`
}

func NewHTTPChecks(db *sql.DB, auditStore audit.Store, listeners ...string) *HTTPChecks {
	excluded := make(map[int]bool)
	for _, listener := range listeners {
		if _, port, err := net.SplitHostPort(listener); err == nil {
			if number, err := strconv.Atoi(port); err == nil {
				excluded[number] = true
			}
		}
	}
	transport := &http.Transport{DisableKeepAlives: true, MaxResponseHeaderBytes: 8 << 10}
	return &HTTPChecks{
		db: db, audit: auditStore, excluded: excluded,
		client: &http.Client{
			Transport: transport, Timeout: 2 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

func (h *HTTPChecks) Routes(r chi.Router) {
	r.Get("/projects/{id}/health", h.get)
	r.Put("/projects/{id}/health", h.set)
	r.Delete("/projects/{id}/health", h.remove)
}

func (h *HTTPChecks) validate(config checkConfig) bool {
	return config.Port >= 1024 && config.Port <= 65535 && !h.excluded[config.Port] &&
		healthPath.MatchString(config.Path) &&
		(config.Path == "/" || path.Clean(config.Path) == strings.TrimSuffix(config.Path, "/"))
}

func (h *HTTPChecks) get(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var port, checkedAt, status sql.NullInt64
	var endpoint sql.NullString
	err := h.db.QueryRowContext(r.Context(), `SELECT c.port,c.path,c.checked_at,c.http_status
		FROM projects p LEFT JOIN project_http_checks c ON p.id=c.project_id WHERE p.id=?`, id).
		Scan(&port, &endpoint, &checkedAt, &status)
	if err != nil {
		healthError(w, err)
		return
	}
	state := checkStatus{Enabled: port.Valid, Status: "disabled", Port: int(port.Int64), Path: endpoint.String}
	if state.Enabled {
		state.Status = "pending"
	}
	if checkedAt.Valid {
		when := time.Unix(checkedAt.Int64, 0).UTC()
		state.CheckedAt, state.HTTPStatus = &when, int(status.Int64)
		state.Status = "down"
		if successful(state.HTTPStatus) {
			state.Status = "up"
		}
	}
	api.JSON(w, http.StatusOK, state)
}

func (h *HTTPChecks) set(w http.ResponseWriter, r *http.Request) {
	var config checkConfig
	if !api.Decode(w, r, &config) {
		return
	}
	if !h.validate(config) {
		api.Error(w, http.StatusBadRequest, "use a local application port and a plain absolute HTTP path")
		return
	}
	id := chi.URLParam(r, "id")
	if err := h.configure(r.Context(), id, &config); err != nil {
		healthError(w, err)
		return
	}
	h.audit.Record(r, "project.health.configure", id, "success")
	api.JSON(w, http.StatusOK, checkStatus{Enabled: true, Status: "pending", Port: config.Port, Path: config.Path})
}

func (h *HTTPChecks) remove(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := h.configure(r.Context(), id, nil); err != nil {
		healthError(w, err)
		return
	}
	h.audit.Record(r, "project.health.disable", id, "success")
	w.WriteHeader(http.StatusNoContent)
}

func healthError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		api.Error(w, http.StatusNotFound, "project not found")
	case errors.Is(err, errCheckLimit):
		api.Error(w, http.StatusConflict, errCheckLimit.Error())
	default:
		api.Error(w, http.StatusInternalServerError, "project health configuration is unavailable")
	}
}

func (h *HTTPChecks) configure(ctx context.Context, id string, config *checkConfig) error {
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var exists int
	if err := tx.QueryRowContext(ctx, "SELECT 1 FROM projects WHERE id=?", id).Scan(&exists); err != nil {
		return err
	}
	if config == nil {
		_, err = tx.ExecContext(ctx, "DELETE FROM project_http_checks WHERE project_id=?", id)
	} else {
		var others int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM project_http_checks WHERE project_id<>?", id).Scan(&others); err != nil {
			return err
		}
		if others >= maxHTTPChecks {
			return errCheckLimit
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO project_http_checks(project_id,revision,port,path) VALUES(?,?,?,?)
			ON CONFLICT(project_id) DO UPDATE SET revision=excluded.revision, port=excluded.port, path=excluded.path,
				checked_at=NULL, http_status=NULL, failures=0`, id, rand.Text(), config.Port, config.Path)
	}
	if err != nil {
		return err
	}
	if err := incidents.Apply(ctx, tx, incidents.Observation{Key: "http/" + id}, time.Now()); err != nil {
		return err
	}
	return tx.Commit()
}

type pendingCheck struct {
	id, name, revision string
	checkConfig
}

func (h *HTTPChecks) Run(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		if err := h.sampleHTTP(ctx); err != nil && ctx.Err() == nil {
			slog.Error("project health sample failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (h *HTTPChecks) sampleHTTP(ctx context.Context) error {
	checks, err := h.targets(ctx)
	if err != nil {
		return err
	}
	work := make(chan pendingCheck, len(checks))
	for _, check := range checks {
		work <- check
	}
	close(work)
	var group sync.WaitGroup
	for range min(4, len(checks)) {
		group.Go(func() {
			for check := range work {
				if ctx.Err() != nil {
					return
				}
				if !h.validate(check.checkConfig) {
					continue
				}
				status := h.probeHTTP(ctx, check.checkConfig)
				if err := h.recordHTTP(ctx, check, status); err != nil && ctx.Err() == nil {
					slog.Error("could not persist project health result", "error", err)
				}
			}
		})
	}
	group.Wait()
	return nil
}

func (h *HTTPChecks) targets(ctx context.Context) ([]pendingCheck, error) {
	rows, err := h.db.QueryContext(ctx, `SELECT p.id,p.name,c.revision,c.port,c.path FROM project_http_checks c
		JOIN projects p ON p.id=c.project_id LIMIT ?`, maxHTTPChecks)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var checks []pendingCheck
	for rows.Next() {
		var check pendingCheck
		if err := rows.Scan(&check.id, &check.name, &check.revision, &check.Port, &check.Path); err != nil {
			return nil, err
		}
		checks = append(checks, check)
	}
	return checks, rows.Err()
}

func (h *HTTPChecks) probeHTTP(ctx context.Context, check checkConfig) int {
	endpoint := "http://127.0.0.1:" + strconv.Itoa(check.Port) + check.Path
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return 0
	}
	response, err := h.client.Do(request)
	if err != nil {
		return 0
	}
	defer response.Body.Close()
	return response.StatusCode
}

func successful(status int) bool { return status >= 200 && status < 300 }

func (h *HTTPChecks) recordHTTP(ctx context.Context, check pendingCheck, status int) error {
	now := time.Now()
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var failures int
	err = tx.QueryRowContext(ctx, `UPDATE project_http_checks
		SET checked_at=?, http_status=?, failures=CASE WHEN ? THEN 0 ELSE min(failures+1,2) END
		WHERE project_id=? AND revision=? RETURNING failures`, now.Unix(), status, successful(status), check.id, check.revision).Scan(&failures)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if failures != 1 {
		summary := "The configured loopback health endpoint did not respond."
		if status != 0 {
			summary = fmt.Sprintf("The configured loopback health endpoint returned HTTP %d.", status)
		}
		if err := incidents.Apply(ctx, tx, incidents.Observation{
			Key: "http/" + check.id, Title: check.name + " health check failed",
			Severity: "warning", Summary: summary, Active: failures >= 2,
		}, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}
