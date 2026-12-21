package platform

import (
	"context"
	"errors"
	"path"
	"regexp"
	"strings"
)

const MaxWorkloadLogs = 32 * 1024

var (
	ErrWorkloadBusy    = errors.New("a project operation is already running")
	ErrWorkloadInvalid = errors.New("invalid project deployment configuration")
	ErrWorkloadState   = errors.New("the requested release or running project is unavailable")
	ErrWorkloadHealth  = errors.New("the release did not pass its HTTP health check")
	workloadID         = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)
	workloadFolder     = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)
	workloadHealthPath = regexp.MustCompile(`^/[a-zA-Z0-9._~/-]{0,239}$`)
	environmentKey     = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]{0,63}$`)
)

type WorkloadConfig struct {
	Runtime    string `json:"runtime"`
	Port       int    `json:"port"`
	HealthPath string `json:"healthPath"`
}

func (c WorkloadConfig) Valid() bool {
	switch c.Runtime {
	case "node", "go", "python", "rust", "php", "docker", "stack":
	default:
		return false
	}
	return c.Port >= 1024 && c.Port <= 65535 && workloadHealthPath.MatchString(c.HealthPath) &&
		(c.HealthPath == "/" || path.Clean(c.HealthPath) == strings.TrimSuffix(c.HealthPath, "/"))
}

func ValidEnvironment(values map[string]string) bool {
	if len(values) > 48 {
		return false
	}
	total := 0
	for key, value := range values {
		total += len(key) + len(value)
		if !environmentKey.MatchString(key) || key == "PORT" || len(value) > 4096 || strings.ContainsAny(value, "\x00\r\n") {
			return false
		}
	}
	return total <= 16*1024
}

type WorkloadRequest struct {
	Action      string            `json:"action"`
	ID          string            `json:"id,omitempty"`
	Folder      string            `json:"folder,omitempty"`
	Config      *WorkloadConfig   `json:"config,omitempty"`
	Environment map[string]string `json:"environment,omitempty"`
}

func (r WorkloadRequest) Valid() bool {
	if r.Action == "capabilities" || r.Action == "inventory" || r.Action == "worker-repair-check" || r.Action == "worker-repair" {
		return r.ID == "" && r.Folder == "" && r.Config == nil && len(r.Environment) == 0
	}
	if !workloadID.MatchString(r.ID) {
		return false
	}
	switch r.Action {
	case "deploy":
		return workloadFolder.MatchString(r.Folder) && r.Config != nil && r.Config.Valid() && ValidEnvironment(r.Environment)
	case "status", "endpoint", "logs", "start", "stop", "restart", "rollback":
		return r.Folder == "" && r.Config == nil && len(r.Environment) == 0
	default:
		return false
	}
}

type WorkloadResult struct {
	Active    string          `json:"active"`
	Previous  string          `json:"previous"`
	Running   bool            `json:"running"`
	Verified  bool            `json:"verified"`
	Port      int             `json:"port,omitempty"`
	Logs      string          `json:"logs,omitempty"`
	Inventory []InventoryItem `json:"inventory,omitempty"`
}

type WorkloadManager interface {
	Workload(context.Context, WorkloadRequest) (WorkloadResult, error)
}
