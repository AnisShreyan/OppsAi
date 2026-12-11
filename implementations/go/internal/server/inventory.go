package server

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"runtime"
	"time"
)

func AvailableDiscoverySources() []string {
	sources := []string{}
	if runtime.GOOS == "linux" || runtime.GOOS == "darwin" {
		sources = append(sources, "processes", "listeners")
	}
	if runtime.GOOS == "linux" {
		if manager, err := os.Stat("/run/systemd/system"); err == nil && manager.IsDir() {
			sources = append(sources, "services")
		}
	}
	return sources
}

const (
	localInventoryTimeout = 3 * time.Second
	maxInventoryOutput    = 8 << 20
)

func readInventoryOutput(reader io.Reader) ([]byte, error) {
	output, err := io.ReadAll(io.LimitReader(reader, maxInventoryOutput+1))
	if err != nil {
		return nil, err
	}
	if len(output) > maxInventoryOutput {
		return nil, errors.New("inventory snapshot exceeded the output limit")
	}
	return output, nil
}

func runInventoryCommand(ctx context.Context, path string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = []string{"LC_ALL=C"}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	output, readErr := readInventoryOutput(stdout)
	if readErr != nil {
		_ = cmd.Process.Kill()
	}
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if readErr != nil {
		return nil, readErr
	}
	return output, waitErr
}
