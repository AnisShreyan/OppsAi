package deployment

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/AnisShreyan/OppsAi/internal/database"
	"github.com/AnisShreyan/OppsAi/internal/platform"
)

type queueWorkload struct {
	calls int
}

func (w *queueWorkload) Workload(_ context.Context, request platform.WorkloadRequest) (platform.WorkloadResult, error) {
	if request.Action == "deploy" {
		w.calls++
		return platform.WorkloadResult{Running: true, Verified: true, Port: 18089}, nil
	}
	return platform.WorkloadResult{}, nil
}

func TestDeploymentQueueResumesRunningJob(t *testing.T) {
	ctx := t.Context()
	db, err := database.Open(filepath.Join(t.TempDir(), "oppsai.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec("INSERT INTO projects(id,name,path,runtime,created_at) VALUES('project','Project','app','docker',1)"); err != nil {
		t.Fatal(err)
	}
	manager := new(queueWorkload)
	handler := &Handler{DB: db, Workloads: manager}
	handler.Init()
	queue := NewJobs(handler)
	if err := queue.Enqueue(ctx, "project"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE project_deployment_jobs SET status='running' WHERE project_id='project'"); err != nil {
		t.Fatal(err)
	}
	worker, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		queue.Run(worker)
	}()
	t.Cleanup(func() { cancel(); <-done })

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		var status string
		if err := db.QueryRow("SELECT status FROM project_deployment_jobs WHERE project_id='project'").Scan(&status); err != nil {
			t.Fatal(err)
		}
		if status == "ready" {
			cancel()
			<-done
			if manager.calls != 1 {
				t.Fatalf("expected one build on resume, got %d", manager.calls)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("deployment remained unfinished")
}
