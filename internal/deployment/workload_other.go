//go:build !linux

package deployment

import (
	"context"
	"os"

	"github.com/AnisShreyan/OppsAi/internal/platform"
)

func RunWorkload(context.Context, string, string, string, string, platform.WorkloadRequest) (platform.WorkloadResult, error) {
	return platform.WorkloadResult{}, os.ErrNotExist
}
