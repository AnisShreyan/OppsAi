package deployment

import (
	"context"
	"errors"
	"time"

	"github.com/AnisShreyan/OppsAi/internal/platform"
)

// AutoDeploy attempts to publish a project immediately after AI creation or update.
// Returns an empty URL without error when automatic deployment is unavailable on this host.
func (h Handler) AutoDeploy(ctx context.Context, id, folder, runtime string) (string, error) {
	if runtime == "static" {
		if _, err := staticOriginURL(h.Origin); err != nil {
			return "", nil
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
		return h.result(id, updated).URL, nil
	}

	switch runtime {
	case "node", "go", "python", "rust", "php", "docker", "stack":
	default:
		return "", nil
	}
	if !h.WorkloadAvailable(ctx) {
		return "", nil
	}
	cfg, vars, err := loadConfiguration(ctx, h.DB, id)
	if err != nil {
		return "", err
	}
	cfg = suggestedConfig(cfg, runtime)
	request := platform.WorkloadRequest{Action: "deploy", ID: id, Folder: folder, Config: &cfg, Environment: vars}
	if !request.Valid() {
		return "", nil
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
