package system

import (
	"context"
	"os"
	"runtime"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/mem"
	sysnet "github.com/shirou/gopsutil/v4/net"
)

type Snapshot struct {
	SampledAt       *time.Time `json:"sampledAt"`
	LogicalCPUs     int        `json:"logicalCPUs,omitempty"`
	RAMTotal        *uint64    `json:"ramTotal"`
	RAMUsed         *uint64    `json:"ramUsed"`
	DiskTotal       *uint64    `json:"diskTotal"`
	DiskUsed        *uint64    `json:"diskUsed"`
	Hostname        string     `json:"hostname"`
	Distribution    string     `json:"distribution"`
	UptimeSeconds   *uint64    `json:"uptimeSeconds"`
	CPUPercent      *float64   `json:"cpuPercent"`
	RAMPercent      *float64   `json:"ramPercent"`
	DiskPercent     *float64   `json:"diskPercent"`
	NetworkReceived *uint64    `json:"networkReceived"`
	NetworkSent     *uint64    `json:"networkSent"`
	RunningServices *int       `json:"runningServices"`
	Projects        *int       `json:"projects"`
	ActiveIncidents *int       `json:"activeIncidents"`
}

func SnapshotHost(ctx context.Context, workspace string) Snapshot {
	snapshot := Snapshot{LogicalCPUs: runtime.NumCPU()}
	snapshot.Hostname, _ = os.Hostname()
	if platform, _, version, err := host.PlatformInformationWithContext(ctx); err == nil {
		snapshot.Distribution = platform
		if version != "" {
			snapshot.Distribution += " " + version
		}
	}
	if uptime, err := host.UptimeWithContext(ctx); err == nil {
		snapshot.UptimeSeconds = &uptime
	}
	if usage, err := cpu.PercentWithContext(ctx, 200*time.Millisecond, false); err == nil && len(usage) > 0 {
		snapshot.CPUPercent = &usage[0]
	}
	if memory, err := mem.VirtualMemoryWithContext(ctx); err == nil {
		snapshot.RAMTotal, snapshot.RAMUsed = &memory.Total, &memory.Used
		snapshot.RAMPercent = &memory.UsedPercent
	}
	if storage, err := disk.UsageWithContext(ctx, workspace); err == nil {
		snapshot.DiskTotal, snapshot.DiskUsed = &storage.Total, &storage.Used
		snapshot.DiskPercent = &storage.UsedPercent
	}
	if network, err := sysnet.IOCountersWithContext(ctx, false); err == nil && len(network) > 0 {
		snapshot.NetworkReceived, snapshot.NetworkSent = &network[0].BytesRecv, &network[0].BytesSent
	}
	sampledAt := time.Now().UTC()
	snapshot.SampledAt = &sampledAt
	return snapshot
}
