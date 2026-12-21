package deployment

import (
	"context"
	"errors"
	"time"

	"github.com/AnisShreyan/OppsAi/internal/platform"
)

var (
	errDeploymentRuntime = errors.New("deployment needs an index.html, a supported runtime, a Dockerfile, or a managed stack manifest")
	errDeploymentEngine  = errors.New("container deployment requires a configured rootless Podman worker")
)

// AutoDeploy builds and verifies the current project source.
func (h Handler) AutoDeploy(ctx context.Context, id, folder, runtime string) (string, error) {
	if runtime == "static" {
		if err := h.validateSnapshotState(); err != nil {
			return "", err
		}
		if h.operations != nil {
			opCtx, finish, ok := h.operations.begin(ctx, id)
			if !ok {
				return "", errBusy
			}
			defer finish()
			ctx = opCtx
		}
		deployCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		updated, err := h.operate(deployCtx, id, folder, "deploy")
		outcome := "success"
		if errors.Is(err, context.Canceled) {
			outcome = "canceled"
		} else if err != nil {
			outcome = "failed"
		}
		if h.Audit.DB != nil {
			_ = h.Audit.RecordContext(ctx, "deployment.deploy", id, outcome)
		}
		if err != nil {
			return "", err
		}
		release := h.result(id, updated)
		if release.URL != "" {
			return release.URL, nil
		}
		return release.PreviewURL, nil
	}

	switch runtime {
	case "node", "go", "python", "rust", "php", "docker", "stack":
	default:
		return "", errDeploymentRuntime
	}
	if !h.WorkloadAvailable(ctx) {
		return "", errDeploymentEngine
	}
	cfg, vars, err := loadConfiguration(ctx, h.DB, id)
	if err != nil {
		return "", err
	}
	cfg = suggestedConfig(cfg, runtime)
	request := platform.WorkloadRequest{Action: "deploy", ID: id, Folder: folder, Config: &cfg, Environment: vars}
	if !request.Valid() {
		return "", platform.ErrWorkloadInvalid
	}
	if h.operations != nil {
		opCtx, finish, ok := h.operations.begin(ctx, id)
		if !ok {
			return "", platform.ErrWorkloadBusy
		}
		defer finish()
		ctx = opCtx
	}
	result, err := h.Workloads.Workload(ctx, request)
	if err == nil && (!result.Verified || !allowedWorkloadPort(result.Port, result.Running, h.ExcludedListeners)) {
		err = platform.ErrWorkloadHealth
	}
	outcome := "success"
	if errors.Is(err, context.Canceled) {
		outcome = "canceled"
	} else if err != nil {
		outcome = "failed"
	}
	if h.Audit.DB != nil {
		_ = h.Audit.RecordContext(ctx, "deployment.deploy", id, outcome)
	}
	if err != nil {
		return "", err
	}
	return h.workloadLiveURL(id, result.Port), nil
}
