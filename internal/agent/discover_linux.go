//go:build linux

package agent

import (
	"context"
	"strconv"
	"strings"
	"sync"

	"github.com/AnisShreyan/OppsAi/internal/platform"
)

func (s server) discover(ctx context.Context) ([]platform.Service, error) {
	var units, containers, processes []platform.Service
	var unitErr, processErr error
	var group sync.WaitGroup
	group.Go(func() { units, unitErr = s.systemd.List(ctx) })
	group.Go(func() { containers = listContainers(ctx) })
	group.Go(func() { processes, processErr = listProcesses(ctx) })
	group.Wait()
	if unitErr != nil && processErr != nil && len(containers) == 0 {
		return nil, ErrOperation
	}
	return append(append(units, containers...), processes...), nil
}

func listProcesses(ctx context.Context) ([]platform.Service, error) {
	raw, err := command(ctx, "/usr/bin/ps", "-e", "-o", "pid=,stat=,comm=")
	if err != nil {
		return nil, err
	}
	return parseProcesses(raw), nil
}

func parseProcesses(raw string) []platform.Service {
	result := make([]platform.Service, 0)
	for line := range strings.SplitSeq(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		pid, err := strconv.Atoi(fields[0])
		if err != nil || pid < 1 {
			continue
		}
		status := "running"
		switch fields[1][0] {
		case 'Z':
			status = "zombie"
		case 'T', 't':
			status = "stopped"
		case 'D':
			status = "blocked"
		case 'S', 'I':
			status = "sleeping"
		}
		result = append(result, platform.Service{
			Name: strings.Join(fields[2:], " ") + " (" + fields[0] + ")",
			PID:  pid, Kind: "process", Status: status,
		})
		if len(result) == 250 {
			break
		}
	}
	return result
}

const dockerSocket = "unix:///run/docker.sock"

func listContainers(ctx context.Context) []platform.Service {
	const template = "{{.ID}}\t{{.Names}}\t{{.State}}"
	raw, err := command(ctx, "/usr/bin/docker", "--host", dockerSocket, "--config", "/run/oppsai-agent/docker-cli",
		"container", "ls", "--all", "--no-trunc", "--last", "100", "--format", template)
	if err != nil {
		return nil
	}
	return parseContainers(raw)
}

func parseContainers(raw string) []platform.Service {
	result := make([]platform.Service, 0)
	for line := range strings.SplitSeq(raw, "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) != 3 || len(fields[0]) != 64 || fields[1] == "" || fields[2] == "" {
			continue
		}
		result = append(result, platform.Service{
			Name: fields[1], Kind: "docker", Status: fields[2],
		})
	}
	return result
}
