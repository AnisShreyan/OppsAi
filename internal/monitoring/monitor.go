package monitoring

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/AnisShreyan/OppsAi/internal/incidents"
	"github.com/AnisShreyan/OppsAi/internal/system"
)

type ServiceState struct{ Name, Status, Kind string }

type Monitor struct {
	Workspace string
	Incidents incidents.Store
	Services  func(context.Context) ([]ServiceState, error)
	Projects  func(context.Context) *int
	mu        sync.RWMutex
	last      system.Snapshot
}

func (m *Monitor) Snapshot(context.Context) system.Snapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.last
}

func (m *Monitor) Run(ctx context.Context) {
	previous := make(map[string]bool)
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	for {
		m.sample(ctx, previous)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (m *Monitor) sample(parent context.Context, previous map[string]bool) {
	ctx, cancel := context.WithTimeout(parent, 8*time.Second)
	defer cancel()
	snapshot := system.SnapshotHost(ctx, m.Workspace)
	observations := []incidents.Observation{}
	addThreshold := func(key, title, severity string, value *float64, limit float64) {
		if value == nil {
			return
		}
		observations = append(observations, incidents.Observation{
			Key: key, Title: title, Severity: severity, Active: *value >= limit,
			Summary: fmt.Sprintf("Measured %.1f%% against a %.0f%% threshold.", *value, limit),
		})
	}
	addThreshold("host/cpu", "High CPU usage", "warning", snapshot.CPUPercent, 90)
	addThreshold("host/memory", "High memory usage", "warning", snapshot.RAMPercent, 90)
	addThreshold("host/disk", "Project disk space is low", "critical", snapshot.DiskPercent, 95)

	if m.Services != nil {
		if services, err := m.Services(ctx); err == nil {
			count := 0
			for _, service := range services {
				if service.Kind == "systemd" && (service.Status == "running" || service.Status == "active") {
					count++
				}
				if service.Name == "" || len(service.Name) > 254 || strings.ContainsAny(service.Name, "\r\n\x00") {
					continue
				}
				if service.Kind == "docker" {
					switch service.Status {
					case "exited", "dead", "running", "paused", "created":
					default:
						continue
					}
					observations = append(observations, incidents.Observation{
						Key: "container/" + service.Name, Title: service.Name + " stopped", Severity: "warning", Active: service.Status == "exited" || service.Status == "dead",
						Summary: "Docker reported a stopped container.",
					})
					continue
				}
				if service.Kind != "systemd" {
					continue
				}
				switch service.Status {
				case "failed", "active", "inactive", "running":
				default:
					continue
				}
				observations = append(observations, incidents.Observation{
					Key: "service/" + service.Name, Title: service.Name + " failed", Severity: "critical", Active: service.Status == "failed",
					Summary: "The management agent reported a failed systemd unit.",
				})
			}
			snapshot.RunningServices = &count
		}
	}
	stable := observations[:0]
	seen := make(map[string]bool, len(observations))
	for _, observation := range observations {
		seen[observation.Key] = observation.Active
		if active, ok := previous[observation.Key]; ok && active == observation.Active {
			stable = append(stable, observation)
		}
	}
	clear(previous)
	for key, active := range seen {
		previous[key] = active
	}
	if err := m.Incidents.Record(ctx, stable, time.Now()); err != nil && ctx.Err() == nil {
		slog.Error("could not persist incident observations", "error", err)
	}
	if m.Projects != nil {
		snapshot.Projects = m.Projects(ctx)
	}
	snapshot.ActiveIncidents = m.Incidents.Count(ctx)
	m.mu.Lock()
	m.last = snapshot
	m.mu.Unlock()
}
