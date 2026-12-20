package platform

import (
	"context"
	"errors"
)

var ErrServiceNotManageable = errors.New("service is outside the management allowlist or is not loaded")

// Service is a service or process visible to the dashboard.
type Service struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	PID        int    `json:"pid"`
	Enabled    bool   `json:"enabled"`
	Kind       string `json:"kind"`
	Manageable bool   `json:"manageable"`
}

type InventoryItem struct {
	Service
	ProjectPath string   `json:"projectPath,omitempty"`
	Stack       string   `json:"stack,omitempty"`
	Ports       []string `json:"ports,omitempty"`
}

// ServiceDiagnostic is the bounded systemd state for one allowlisted unit.
type ServiceDiagnostic struct {
	Service
	SubState   string `json:"subState"`
	Result     string `json:"result"`
	ExitStatus int    `json:"exitStatus"`
}

type RecoveryManager interface {
	InspectService(context.Context, string) (ServiceDiagnostic, error)
	RestartFailedService(context.Context, string) error
}

// ServiceManager defines the operations implemented by an init-system adapter.
type ServiceManager interface {
	List(context.Context) ([]Service, error)
	Logs(context.Context, string) (string, error)
	Change(context.Context, string, string) error
}
