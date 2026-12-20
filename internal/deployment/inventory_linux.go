//go:build linux

package deployment

import (
	"context"
	"encoding/json"
	"net"
	"regexp"
	"strconv"
	"strings"

	"github.com/AnisShreyan/OppsAi/internal/platform"
)

const (
	inventoryProjectLabel = "io.oppsai.project"
	inventoryServiceLabel = "io.oppsai.service"
)

var inventoryFolder = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)

type listedContainer struct {
	Names  []string
	State  string
	Labels map[string]string
	Ports  []struct {
		HostIP   string `json:"host_ip"`
		HostPort int    `json:"host_port"`
		Protocol string
	}
}

func (e workloadEngine) inventory(ctx context.Context) (platform.WorkloadResult, error) {
	raw, err := e.podman(ctx, "ps", "--last=60", "--filter", "status=running", "--filter", "label="+inventoryProjectLabel,
		"--format", "json")
	if err != nil {
		return platform.WorkloadResult{}, err
	}
	var containers []listedContainer
	if err := json.Unmarshal([]byte(raw), &containers); err != nil {
		return platform.WorkloadResult{}, err
	}
	var result platform.WorkloadResult
	for _, container := range containers {
		folder := container.Labels[inventoryProjectLabel]
		if container.State != "running" || len(container.Names) == 0 || !strings.HasPrefix(container.Names[0], "oppsai-") || !inventoryFolder.MatchString(folder) {
			continue
		}
		name := container.Names[0]
		if service := container.Labels[inventoryServiceLabel]; service != "" && len(service) <= 32 {
			name = folder + " / " + service
		}
		item := platform.InventoryItem{Service: platform.Service{Name: name, Kind: "podman", Status: "running"}, ProjectPath: folder}
		for _, port := range container.Ports {
			if port.Protocol == "tcp" && net.ParseIP(port.HostIP) != nil && port.HostPort > 0 && port.HostPort <= 65535 {
				item.Ports = append(item.Ports, net.JoinHostPort(port.HostIP, strconv.Itoa(port.HostPort)))
			}
		}
		result.Inventory = append(result.Inventory, item)
	}
	return result, nil
}
