//go:build linux

package agent

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/AnisShreyan/OppsAi/internal/platform"
)

var listenerPID = regexp.MustCompile(`\bpid=([0-9]+),`)

func (s server) inventory(ctx context.Context) ([]platform.InventoryItem, error) {
	var units []platform.Service
	var containers, managed []platform.InventoryItem
	var rawProcesses, rawSockets string
	var unitErr, processErr, socketErr error
	var group sync.WaitGroup
	group.Go(func() { units, unitErr = s.systemd.List(ctx) })
	group.Go(func() { containers = listContainers(ctx) })
	if s.workloads != nil {
		group.Go(func() {
			reply := s.workloads.run(ctx, s.workspace.Name(), platform.WorkloadRequest{Action: "inventory"})
			if reply.Failure == "" {
				managed = reply.Result.Inventory
			}
		})
	}
	group.Go(func() {
		rawProcesses, processErr = command(ctx, "/usr/bin/ps", "-e", "-o", "pid=,stat=,comm=")
	})
	group.Go(func() {
		rawSockets, socketErr = command(ctx, "/usr/bin/ss", "-H", "-lntp")
	})
	group.Wait()
	if unitErr != nil && processErr != nil && socketErr != nil && len(containers) == 0 && len(managed) == 0 {
		return nil, ErrOperation
	}
	listeners := parseListeners(rawSockets)
	return assembleInventory(s.workspace.Name(), units, containers, managed, parseProcessLimit(rawProcesses, 0), listeners), nil
}

func assembleInventory(workspace string, units []platform.Service, containers, managed []platform.InventoryItem, processes []platform.Service, listeners []platform.InventoryItem) []platform.InventoryItem {
	containerPorts := make(map[string]bool)
	recordContainerPorts := func(item platform.InventoryItem) {
		for _, raw := range item.Ports {
			if addr := publishedAddress(raw); addr != "" {
				containerPorts[addr] = true
			}
		}
	}
	result := append([]platform.InventoryItem{}, managed...)
	for _, item := range managed {
		recordContainerPorts(item)
	}
	for _, item := range containers {
		if item.Status == "running" || item.Status == "restarting" {
			recordContainerPorts(item)
			result = append(result, item)
		}
	}
	bound := make(map[int][]string)
	for _, item := range listeners {
		port := item.Ports[0]
		if item.PID > 0 && !containerPorts[port] && !slices.Contains(bound[item.PID], port) && len(bound[item.PID]) < 16 {
			bound[item.PID] = append(bound[item.PID], port)
		}
	}
	observed := make(map[int]bool)
	for _, unit := range units {
		item := platform.InventoryItem{Service: unit}
		if item.Status == "active" {
			item.ProjectPath = workspaceForPID(workspace, item.PID)
			item.Ports = bound[item.PID]
			observed[item.PID] = item.PID > 0
			result = append(result, item)
		}
	}
	addedProcesses := 0
	for _, service := range processes {
		item := platform.InventoryItem{Service: service}
		if observed[item.PID] || item.Status == "stopped" || item.Status == "zombie" {
			continue
		}
		item.ProjectPath = workspaceForPID(workspace, item.PID)
		item.Ports = bound[item.PID]
		if item.ProjectPath != "" || len(item.Ports) > 0 {
			observed[item.PID] = true
			result = append(result, item)
			addedProcesses++
			if addedProcesses == 512 {
				break
			}
		}
	}
	for _, item := range listeners {
		if (item.PID == 0 || !observed[item.PID]) && !containerPorts[item.Ports[0]] {
			result = append(result, item)
		}
	}
	return result
}

func publishedAddress(raw string) string {
	addr, _, _ := strings.Cut(raw, "->")
	return strings.TrimSpace(addr)
}

func workspaceForPID(workspace string, pid int) string {
	if pid <= 0 {
		return ""
	}
	cwd, err := os.Readlink("/proc/" + strconv.Itoa(pid) + "/cwd")
	if err != nil {
		return ""
	}
	relative, err := filepath.Rel(workspace, cwd)
	if err != nil || !filepath.IsLocal(relative) || relative == "." {
		return ""
	}
	folder, _, _ := strings.Cut(relative, "/")
	if strings.HasPrefix(folder, ".") || len(folder) > 64 {
		return ""
	}
	return folder
}

func parseListeners(raw string) []platform.InventoryItem {
	var items []platform.InventoryItem
	for line := range strings.SplitSeq(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 || fields[0] != "LISTEN" || len(fields[3]) > 128 {
			continue
		}
		local := fields[3]
		matches := listenerPID.FindAllStringSubmatch(strings.Join(fields[5:], " "), 16)
		if len(matches) == 0 {
			items = append(items, platform.InventoryItem{Service: platform.Service{Name: local, Kind: "listener", Status: "listening"}, Ports: []string{local}})
		}
		for _, match := range matches {
			pid, _ := strconv.Atoi(match[1])
			items = append(items, platform.InventoryItem{Service: platform.Service{Name: local, Kind: "listener", Status: "listening", PID: pid}, Ports: []string{local}})
		}
		if len(items) >= 512 {
			break
		}
	}
	return items
}
