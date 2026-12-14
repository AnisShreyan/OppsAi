package agent

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/AnisShreyan/OppsAi/internal/platform"
)

type systemd struct{ units map[string]bool }

const maxCommandOutput = 512 * 1024

var systemEnvironment = []string{"PATH=/usr/bin:/bin", "LANG=C", "SYSTEMD_COLORS=0", "SYSTEMD_PAGERSECURE=1"}

type cappedBuffer struct {
	body      bytes.Buffer
	truncated bool
}

func (buffer *cappedBuffer) Write(input []byte) (int, error) {
	room := maxCommandOutput - buffer.body.Len()
	if len(input) > room {
		buffer.truncated = true
		_, _ = buffer.body.Write(input[:room])
		return len(input), nil
	}
	return buffer.body.Write(input)
}

func command(ctx context.Context, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = systemEnvironment
	cmd.WaitDelay = time.Second
	var output cappedBuffer
	cmd.Stdout = &output
	if err := cmd.Run(); err != nil {
		return "", ErrOperation
	}
	if output.truncated {
		return output.body.String(), errors.New("Linux command output exceeded its limit")
	}
	return output.body.String(), nil
}

func (s systemd) List(ctx context.Context) ([]platform.Service, error) {
	raw, err := command(ctx, "/usr/bin/systemctl", "list-units", "--all", "--type=service", "--full", "--no-pager", "--no-legend", "--plain")
	if err != nil {
		return nil, err
	}
	services := parseUnits(raw, s.units)
	details := []string{"show", "--no-pager", "--property=Id,MainPID,UnitFileState,LoadState,ActiveState", "--"}
	loaded := make(map[string]bool, len(services))
	for _, service := range services {
		details = append(details, service.Name)
		loaded[service.Name] = true
	}
	for _, unit := range slices.Sorted(maps.Keys(s.units)) {
		// A bare template has no unit instance for systemctl show to query.
		if !loaded[unit] && !strings.HasSuffix(unit, "@.service") {
			details = append(details, unit)
		}
	}
	if len(details) == 4 {
		return services, nil
	}
	raw, err = command(ctx, "/usr/bin/systemctl", details...)
	if err == nil {
		services = applyDetails(services, raw, s.units)
	}
	return services, nil
}

func parseUnits(raw string, managed map[string]bool) []platform.Service {
	result := make([]platform.Service, 0)
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 || !unitName.MatchString(fields[0]) {
			continue
		}
		result = append(result, platform.Service{
			Name: fields[0], Status: fields[2], Kind: "systemd", Manageable: managed[fields[0]],
		})
		if len(result) == 500 {
			break
		}
	}
	return result
}

func applyDetails(services []platform.Service, raw string, managed map[string]bool) []platform.Service {
	byName := make(map[string]int, len(services))
	for i := range services {
		byName[services[i].Name] = i
	}
	for _, section := range strings.Split(raw, "\n\n") {
		fields := make(map[string]string, 3)
		for _, line := range strings.Split(section, "\n") {
			key, value, ok := strings.Cut(line, "=")
			if ok {
				fields[key] = value
			}
		}
		name := fields["Id"]
		i, listed := byName[name]
		if !listed {
			if !managed[name] || fields["LoadState"] != "loaded" {
				continue
			}
			i = len(services)
			byName[name] = i
			services = append(services, platform.Service{
				Name: name, Kind: "systemd", Status: fields["ActiveState"], Manageable: true,
			})
		}
		services[i].PID, _ = strconv.Atoi(fields["MainPID"])
		services[i].Enabled = fields["UnitFileState"] == "enabled" || fields["UnitFileState"] == "enabled-runtime"
	}
	return services
}

func (s systemd) Logs(ctx context.Context, unit string) (string, error) {
	if !unitName.MatchString(unit) || !s.units[unit] {
		return "", ErrForbidden
	}
	return command(ctx, "/usr/bin/journalctl", "--unit", unit, "--lines", "200", "--output", "short-iso", "--no-pager")
}

func (s systemd) Inspect(ctx context.Context, unit string) (platform.ServiceDiagnostic, error) {
	if !unitName.MatchString(unit) || !s.units[unit] {
		return platform.ServiceDiagnostic{}, ErrForbidden
	}
	raw, err := command(ctx, "/usr/bin/systemctl", "show",
		"--property=Id,LoadState,ActiveState,SubState,Result,MainPID,ExecMainStatus", "--", unit)
	if err != nil {
		return platform.ServiceDiagnostic{}, err
	}
	fields := make(map[string]string, 7)
	for line := range strings.SplitSeq(raw, "\n") {
		key, value, ok := strings.Cut(line, "=")
		if ok && len(value) <= 256 {
			fields[key] = value
		}
	}
	if fields["Id"] != unit || fields["LoadState"] != "loaded" {
		return platform.ServiceDiagnostic{}, ErrForbidden
	}
	pid, _ := strconv.Atoi(fields["MainPID"])
	exit, _ := strconv.Atoi(fields["ExecMainStatus"])
	return platform.ServiceDiagnostic{
		Service:  platform.Service{Name: unit, Kind: "systemd", Status: fields["ActiveState"], PID: pid, Manageable: true},
		SubState: fields["SubState"], Result: fields["Result"], ExitStatus: exit,
	}, nil
}

func (s systemd) RestartFailed(ctx context.Context, unit string) error {
	state, err := s.Inspect(ctx, unit)
	if err != nil {
		return err
	}
	if state.Status != "failed" {
		return ErrForbidden
	}
	_, err = command(ctx, "/usr/bin/systemctl", "restart", "--no-ask-password", "--", unit)
	return err
}

func validServiceAction(action string) bool {
	switch action {
	case "start", "stop", "restart", "enable", "disable":
		return true
	default:
		return false
	}
}

func (s systemd) Change(ctx context.Context, unit, action string) error {
	if !unitName.MatchString(unit) || !s.units[unit] || !validServiceAction(action) {
		return ErrForbidden
	}
	canonical, err := command(ctx, "/usr/bin/systemctl", "show", "--property=Id", "--value", "--", unit)
	if err != nil || strings.TrimSpace(canonical) != unit {
		return ErrForbidden
	}
	_, err = command(ctx, "/usr/bin/systemctl", action, "--no-ask-password", "--", unit)
	return err
}
