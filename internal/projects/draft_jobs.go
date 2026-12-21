package projects

import (
	"context"
	"crypto/rand"
	"net/http"
	"sync"
	"time"

	"github.com/AnisShreyan/OppsAi/internal/api"
	"github.com/go-chi/chi/v5"
)

const (
	draftJobTimeout   = 5*time.Minute + 10*time.Second
	draftJobRetention = 10 * time.Minute
	maxDraftJobs      = 16
)

type draftJob struct {
	owner   string
	cancel  context.CancelFunc
	expires time.Time
	result  draft
	status  int
	err     error
}

type draftJobs struct {
	handler Handler
	ctx     context.Context
	cancel  context.CancelFunc
	mu      sync.Mutex
	jobs    map[string]*draftJob
	active  bool
	worker  sync.WaitGroup
}

func (h Handler) DraftJobs(ctx context.Context) *draftJobs {
	ctx, cancel := context.WithCancel(ctx)
	return &draftJobs{handler: h, ctx: ctx, cancel: cancel, jobs: make(map[string]*draftJob)}
}

func (j *draftJobs) Routes(router chi.Router) {
	router.Post("/projects/draft/jobs", j.start)
	router.Get("/projects/draft/jobs/{jobId}", j.get)
	router.Delete("/projects/draft/jobs/{jobId}", j.remove)
}

func (j *draftJobs) Close() {
	j.mu.Lock()
	j.cancel()
	j.mu.Unlock()
	j.worker.Wait()
}

func (j *draftJobs) start(w http.ResponseWriter, r *http.Request) {
	owner := api.SessionID(r)
	if owner == "" {
		api.Error(w, http.StatusUnauthorized, "sign in to generate a draft")
		return
	}
	kind, prompt, ok := j.handler.draftPrompt(w, r)
	if !ok {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.ctx.Err() != nil {
		api.Error(w, http.StatusServiceUnavailable, "project generation is shutting down")
		return
	}
	if j.active {
		api.Error(w, http.StatusConflict, "another project draft is being generated")
		return
	}
	now := time.Now()
	for id, job := range j.jobs {
		if now.After(job.expires) {
			delete(j.jobs, id)
		}
	}
	if len(j.jobs) >= maxDraftJobs {
		api.Error(w, http.StatusTooManyRequests, "too many draft results are waiting to be collected")
		return
	}
	id := rand.Text()
	ctx, cancel := context.WithTimeout(j.ctx, draftJobTimeout)
	job := &draftJob{owner: owner, cancel: cancel}
	j.jobs[id] = job
	j.active = true
	j.worker.Go(func() {
		defer cancel()
		result, status, err := j.handler.runDraft(ctx, kind, prompt)
		j.mu.Lock()
		defer j.mu.Unlock()
		j.active = false
		job.result, job.status, job.err = result, status, err
		job.expires = time.Now().Add(draftJobRetention)
	})
	api.JSON(w, http.StatusAccepted, map[string]string{"id": id})
}

func (j *draftJobs) find(r *http.Request) (string, *draftJob) {
	id := chi.URLParam(r, "jobId")
	job := j.jobs[id]
	if job == nil || job.owner != api.SessionID(r) || job.status != 0 && time.Now().After(job.expires) {
		return id, nil
	}
	return id, job
}

func (j *draftJobs) get(w http.ResponseWriter, r *http.Request) {
	j.mu.Lock()
	_, job := j.find(r)
	var snapshot draftJob
	if job != nil {
		snapshot = *job
	}
	j.mu.Unlock()
	switch {
	case job == nil:
		api.Error(w, http.StatusNotFound, "draft job expired or was canceled")
	case snapshot.status == 0:
		api.JSON(w, http.StatusAccepted, map[string]string{"status": "generating"})
	case snapshot.err != nil:
		api.Error(w, snapshot.status, snapshot.err.Error())
	default:
		api.JSON(w, http.StatusOK, snapshot.result)
	}
}

func (j *draftJobs) remove(w http.ResponseWriter, r *http.Request) {
	j.mu.Lock()
	defer j.mu.Unlock()
	id, job := j.find(r)
	if job != nil {
		job.cancel()
		delete(j.jobs, id)
	}
	w.WriteHeader(http.StatusNoContent)
}
