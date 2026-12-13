package platform

import "context"

// Service is a service or process visible to the dashboard.
type Service struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	PID        int    `json:"pid"`
	Enabled    bool   `json:"enabled"`
	Kind       string `json:"kind"`
	Manageable bool   `json:"manageable"`
}

// ServiceManager defines the operations implemented by an init-system adapter.
type ServiceManager interface {
	List(context.Context) ([]Service, error)
	Logs(context.Context, string) (string, error)
	Change(context.Context, string, string) error
}
