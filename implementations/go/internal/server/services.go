package server

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

var ErrServiceDiscoveryUnsupported = errors.New("service discovery requires a Linux host running systemd")

type SystemService struct {
	Name          string `json:"name"`
	Description   string `json:"description,omitempty"`
	LoadState     string `json:"loadState,omitempty"`
	ActiveState   string `json:"activeState,omitempty"`
	SubState      string `json:"subState,omitempty"`
	UnitFileState string `json:"unitFileState,omitempty"`
}

func ServiceInventory(ctx context.Context) ([]SystemService, error) {
	if runtime.GOOS != "linux" {
		return nil, ErrServiceDiscoveryUnsupported
	}
	ctx, cancel := context.WithTimeout(ctx, localInventoryTimeout)
	defer cancel()

	return discoverSystemdServices(ctx, systemctlPath(), runInventoryCommand)
}

func systemctlPath() string {
	const systemctl = "/usr/bin/systemctl"
	if _, err := os.Stat(systemctl); errors.Is(err, fs.ErrNotExist) {
		return "/bin/systemctl"
	}
	return systemctl
}

func discoverSystemdServices(
	ctx context.Context,
	systemctl string,
	run func(context.Context, string, ...string) ([]byte, error),
) ([]SystemService, error) {
	options := []string{"--system", "--type=service", "--no-pager", "--no-legend", "--no-ask-password", "--plain", "--full"}
	loaded, err := run(ctx, systemctl, append(options, "list-units", "--all")...)
	if err != nil {
		return nil, fmt.Errorf("list loaded systemd services: %w", err)
	}
	// Limit the manager's unit file scan to services as well as filtering the display.
	installed, err := run(ctx, systemctl, append(options, "list-unit-files", "*.service")...)
	if err != nil {
		return nil, fmt.Errorf("list installed systemd service files: %w", err)
	}
	return mergeSystemdServices(ctx, string(loaded), string(installed))
}

func mergeSystemdServices(ctx context.Context, loaded, installed string) ([]SystemService, error) {
	byName := make(map[string]SystemService)
	for line := range strings.SplitSeq(loaded, "\n") {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		fields := strings.Fields(line)
		if len(fields) > 0 && fields[0] == "●" {
			fields = fields[1:]
		}
		if len(fields) == 0 || !isServiceName(fields[0]) {
			continue
		}
		if len(fields) < 4 {
			return nil, errors.New("incomplete runtime state in systemctl output")
		}
		name := fields[0]
		byName[name] = SystemService{
			Name: name, LoadState: fields[1], ActiveState: fields[2], SubState: fields[3],
			Description: strings.Join(fields[4:], " "),
		}
	}
	for line := range strings.SplitSeq(installed, "\n") {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		fields := strings.Fields(line)
		if len(fields) == 0 || !isServiceName(fields[0]) {
			continue
		}
		if len(fields) < 2 {
			return nil, errors.New("incomplete unit file state in systemctl output")
		}
		name := fields[0]
		service := byName[name]
		service.Name = name
		service.UnitFileState = fields[1]
		byName[name] = service
	}
	services := make([]SystemService, 0, len(byName))
	for _, service := range byName {
		services = append(services, service)
	}
	slices.SortFunc(services, func(a, b SystemService) int {
		return cmp.Compare(a.Name, b.Name)
	})
	return services, nil
}

var serviceName = regexp.MustCompile(`^[A-Za-z0-9:_.\\-][A-Za-z0-9:_.@\\-]*\.service$`)

func isServiceName(name string) bool {
	return len(name) <= 255 && serviceName.MatchString(name)
}
