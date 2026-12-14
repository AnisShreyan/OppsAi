package agent

import (
	"context"
	"errors"
	"os"

	"github.com/AnisShreyan/OppsAi/internal/platform"
)

type WorkloadReply struct {
	Result  platform.WorkloadResult `json:"result"`
	Failure string                  `json:"failure,omitempty"`
}

func WorkloadOutput(result platform.WorkloadResult, err error) WorkloadReply {
	reply := WorkloadReply{Result: result}
	switch {
	case err == nil:
	case errors.Is(err, platform.ErrWorkloadInvalid):
		reply.Failure = "invalid"
	case errors.Is(err, platform.ErrWorkloadBusy):
		reply.Failure = "busy"
	case errors.Is(err, platform.ErrWorkloadState):
		reply.Failure = "state"
	case errors.Is(err, platform.ErrWorkloadHealth):
		reply.Failure = "health"
	case errors.Is(err, os.ErrNotExist):
		reply.Failure = "unavailable"
	default:
		reply.Failure = "failed"
	}
	return reply
}

func (client *Client) Workload(ctx context.Context, req platform.WorkloadRequest) (platform.WorkloadResult, error) {
	if !req.Valid() {
		return platform.WorkloadResult{}, platform.ErrWorkloadInvalid
	}
	reply, _, err := client.exchange(ctx, request{Op: "workload", Workload: &req}, false)
	if err != nil {
		return platform.WorkloadResult{}, err
	}
	if reply.Workload == nil {
		return platform.WorkloadResult{}, ErrUnavailable
	}
	switch reply.Workload.Failure {
	case "":
		return reply.Workload.Result, nil
	case "invalid":
		err = platform.ErrWorkloadInvalid
	case "busy":
		err = platform.ErrWorkloadBusy
	case "state":
		err = platform.ErrWorkloadState
	case "health":
		err = platform.ErrWorkloadHealth
	case "unavailable":
		err = ErrUnavailable
	default:
		err = ErrOperation
	}
	return platform.WorkloadResult{}, err
}
