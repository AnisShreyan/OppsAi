package deployment

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/AnisShreyan/OppsAi/internal/api"
	"github.com/AnisShreyan/OppsAi/internal/platform"
	"github.com/go-chi/chi/v5"
)

type Jobs struct {
	handler *Handler
	wake    chan struct{}
}

func NewJobs(handler *Handler) *Jobs {
	return &Jobs{handler: handler, wake: make(chan struct{}, 1)}
}

func (j *Jobs) Routes(router chi.Router) {
	router.Get("/projects/{id}/deployment/job", j.status)
	router.Post("/projects/{id}/deployment/job", j.start)
}

func (j *Jobs) Enqueue(ctx context.Context, id string) error {
	_, err := j.handler.DB.ExecContext(ctx, `INSERT INTO project_deployment_jobs(project_id,status,updated_at)
		VALUES (?,'queued',unixepoch())
		ON CONFLICT(project_id) DO UPDATE SET status='queued', updated_at=unixepoch(),
			message='', revision=revision+1`, id)
	if err == nil {
		select {
		case j.wake <- struct{}{}:
		default:
		}
	}
	return err
}

func (j *Jobs) status(w http.ResponseWriter, r *http.Request) {
	id, _, _, err := j.handler.lookupProject(r)
	if err != nil {
		deploymentError(w, err)
		return
	}
	var state, detail string
	err = j.handler.DB.QueryRowContext(r.Context(), "SELECT status,message FROM project_deployment_jobs WHERE project_id=?", id).Scan(&state, &detail)
	if errors.Is(err, sql.ErrNoRows) {
		state = "idle"
	} else if err != nil {
		deploymentError(w, err)
		return
	}
	api.JSON(w, http.StatusOK, map[string]string{"status": state, "message": detail})
}

func (j *Jobs) start(w http.ResponseWriter, r *http.Request) {
	id, _, _, err := j.handler.lookupProject(r)
	if err == nil {
		err = j.Enqueue(r.Context(), id)
	}
	if err != nil {
		deploymentError(w, err)
		return
	}
	api.JSON(w, http.StatusAccepted, map[string]string{"status": "queued"})
}

func (j *Jobs) Run(ctx context.Context) {
	// If the dashboard stopped during deployment, recheck and rebuild that revision.
	if _, err := j.handler.DB.ExecContext(ctx, "UPDATE project_deployment_jobs SET status='queued' WHERE status='running'"); err != nil {
		slog.Error("restore project deployments", "error", err)
	}
	ticker := time.NewTicker(4 * time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		worked, err := j.runNext(ctx)
		if err != nil && ctx.Err() == nil {
			slog.Error("process deployment queue", "error", err)
		}
		if worked && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
		case <-j.wake:
		case <-ticker.C:
		}
	}
}

func (j *Jobs) runNext(ctx context.Context) (bool, error) {
	var id, folder, runtime string
	var revision int64
	err := j.handler.DB.QueryRowContext(ctx, `UPDATE project_deployment_jobs SET status='running'
		WHERE project_id = (SELECT project_id FROM project_deployment_jobs
		                    WHERE status='queued' ORDER BY updated_at,project_id LIMIT 1)
		RETURNING project_id, revision,
		  (SELECT path FROM projects WHERE id=project_id),
		  (SELECT runtime FROM projects WHERE id=project_id)`).Scan(&id, &revision, &folder, &runtime)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	_, err = j.handler.AutoDeploy(ctx, id, folder, runtime)
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	status, message := "ready", ""
	if err != nil {
		status, message = "failed", deploymentJobMessage(err)
	}
	_, err = j.handler.DB.ExecContext(ctx, `UPDATE project_deployment_jobs SET status=?,message=?,updated_at=unixepoch()
		WHERE project_id=? AND revision=?`, status, message, id, revision)
	return true, err
}

func deploymentJobMessage(err error) string {
	switch {
	case errors.Is(err, errInvalidSource), errors.Is(err, platform.ErrWorkloadInvalid),
		errors.Is(err, platform.ErrWorkloadHealth), errors.Is(err, errDeploymentRuntime),
		errors.Is(err, errDeploymentEngine), errors.Is(err, platform.ErrWorkloadBusy), errors.Is(err, errBusy):
		return err.Error()
	case errors.Is(err, context.Canceled):
		return "Deployment canceled."
	default:
		return "Deployment failed. Check the deployment logs and project configuration, then retry."
	}
}
