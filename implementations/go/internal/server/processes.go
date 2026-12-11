package server

import (
	"cmp"
	"context"
	"errors"
	"math"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

const (
	DefaultProcessLimit = 50
	MaxProcessLimit     = 200
)

type ProcessInfo struct {
	PID         int32    `json:"pid"`
	Name        string   `json:"name"`
	State       string   `json:"state"`
	CPUPercent  *float64 `json:"cpuPercent"`
	MemoryBytes *uint64  `json:"memoryBytes"`
}

type ProcessPage struct {
	Processes    []ProcessInfo `json:"processes"`
	NextAfterPID *int32        `json:"nextAfterPid"`
}

func ProcessInventory(ctx context.Context, afterPID int32, limit int) (ProcessPage, error) {
	if limit < 1 || limit > MaxProcessLimit {
		return ProcessPage{}, errors.New("invalid process page size")
	}

	// The accounting name selects a kernel process label on macOS.
	nameColumn := "comm="
	if runtime.GOOS == "darwin" {
		nameColumn = "ucomm="
	}
	ctx, cancel := context.WithTimeout(ctx, localInventoryTimeout)
	defer cancel()
	output, err := runInventoryCommand(ctx, "/bin/ps", "-A", "-o", "pid=", "-o", "state=", "-o", "pcpu=", "-o", "rss=", "-o", nameColumn)
	if err != nil {
		return ProcessPage{}, err
	}
	return processPage(string(output), afterPID, limit), nil
}

func processPage(snapshot string, afterPID int32, limit int) ProcessPage {
	processes := make([]ProcessInfo, 0)
	for line := range strings.SplitSeq(snapshot, "\n") {
		process, ok := parseProcess(line)
		if ok && process.PID > afterPID {
			processes = append(processes, process)
		}
	}
	slices.SortFunc(processes, func(a, b ProcessInfo) int {
		return cmp.Compare(a.PID, b.PID)
	})
	page := ProcessPage{Processes: processes}
	if len(processes) > limit {
		lastPID := processes[limit-1].PID
		page.Processes = processes[:limit]
		page.NextAfterPID = &lastPID
	}
	return page
}

func parseProcess(line string) (ProcessInfo, bool) {
	var fields [4]string
	for i := range fields {
		line = strings.TrimLeft(line, " \t")
		end := strings.IndexAny(line, " \t")
		if end == -1 {
			if i < len(fields)-1 || line == "" {
				return ProcessInfo{}, false
			}
			end = len(line)
		}
		fields[i], line = line[:end], line[end:]
	}
	pid, err := strconv.ParseInt(fields[0], 10, 32)
	if err != nil || pid < 0 {
		return ProcessInfo{}, false
	}
	info := ProcessInfo{
		PID: int32(pid), Name: strings.TrimSpace(line), State: processState(fields[1][0]),
	}
	if cpu, err := strconv.ParseFloat(fields[2], 64); err == nil && validLoad(cpu) {
		info.CPUPercent = &cpu
	}
	if rss, err := strconv.ParseUint(fields[3], 10, 64); err == nil && rss <= math.MaxUint64/1024 {
		bytes := rss * 1024
		info.MemoryBytes = &bytes
	}
	return info, true
}

func processState(code byte) string {
	switch code {
	case 'R':
		return "running"
	case 'S':
		return "sleeping"
	case 'I':
		return "idle"
	case 'D', 'U':
		return "blocked"
	case 'T', 't':
		return "stopped"
	case 'Z':
		return "zombie"
	case 'X', 'x':
		return "dead"
	default:
		return "unknown"
	}
}
