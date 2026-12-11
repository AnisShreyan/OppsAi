package server

import (
	"context"
	"errors"
	"fmt"
	"math"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

var (
	ErrInvalidServiceName = errors.New("invalid systemd service name")
	ErrServiceNotFound    = errors.New("systemd service not found")
)

type SystemServiceDetail struct {
	SystemService
	MainPID        *uint64  `json:"mainPid,omitempty"`
	TasksCurrent   *uint64  `json:"tasksCurrent,omitempty"`
	MemoryBytes    *uint64  `json:"memoryBytes,omitempty"`
	CPUTimeSeconds *float64 `json:"cpuTimeSeconds,omitempty"`
}

func ServiceDetail(ctx context.Context, name string) (SystemServiceDetail, error) {
	if !isServiceName(name) {
		return SystemServiceDetail{}, ErrInvalidServiceName
	}
	if runtime.GOOS != "linux" {
		return SystemServiceDetail{}, ErrServiceDiscoveryUnsupported
	}
	ctx, cancel := context.WithTimeout(ctx, localInventoryTimeout)
	defer cancel()
	return inspectSystemdService(ctx, name, systemctlPath(), runInventoryCommand)
}

func inspectSystemdService(
	ctx context.Context,
	name, systemctl string,
	run func(context.Context, string, ...string) ([]byte, error),
) (SystemServiceDetail, error) {
	services, err := discoverSystemdServices(ctx, systemctl, run)
	if err != nil {
		return SystemServiceDetail{}, err
	}
	index := slices.IndexFunc(services, func(service SystemService) bool { return service.Name == name })
	if index < 0 {
		return SystemServiceDetail{}, ErrServiceNotFound
	}
	detail := SystemServiceDetail{SystemService: services[index]}
	// Installed-only units have no runtime metrics. Keep their reported file state.
	if detail.LoadState == "" || detail.LoadState == "not-found" {
		return detail, nil
	}
	const properties = "--property=Id,Description,LoadState,ActiveState,SubState,UnitFileState,MainPID,TasksCurrent,MemoryCurrent,CPUUsageNSec"
	output, err := run(ctx, systemctl, "--system", "--no-pager", "--no-ask-password", "--all", properties, "--", "show", name)
	if err != nil {
		return SystemServiceDetail{}, fmt.Errorf("read systemd service properties: %w", err)
	}
	return parseSystemdServiceDetail(detail, string(output))
}

func parseSystemdServiceDetail(detail SystemServiceDetail, output string) (SystemServiceDetail, error) {
	var id, loadState string
	for line := range strings.SplitSeq(output, "\n") {
		key, value, _ := strings.Cut(line, "=")
		switch key {
		case "Id":
			id = value
		case "Description":
			detail.Description = value
		case "LoadState":
			loadState = value
		case "ActiveState":
			detail.ActiveState = value
		case "SubState":
			detail.SubState = value
		case "UnitFileState":
			detail.UnitFileState = value
		case "MainPID":
			if pid := systemdCounter(value); pid != nil && *pid > 0 {
				detail.MainPID = pid
			}
		case "TasksCurrent":
			detail.TasksCurrent = systemdCounter(value)
		case "MemoryCurrent":
			detail.MemoryBytes = systemdCounter(value)
		case "CPUUsageNSec":
			if ns := systemdCounter(value); ns != nil {
				seconds := float64(*ns) / 1e9
				detail.CPUTimeSeconds = &seconds
			}
		}
	}
	if id != detail.Name || loadState == "" {
		return SystemServiceDetail{}, errors.New("systemctl did not return properties for the selected service")
	}
	detail.LoadState = loadState
	return detail, nil
}

func systemdCounter(value string) *uint64 {
	n, err := strconv.ParseUint(value, 10, 64)
	if err != nil || n == math.MaxUint64 {
		return nil
	}
	return &n
}
