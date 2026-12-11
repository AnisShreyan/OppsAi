package server

import (
	"context"
	"math"
	"os"
	"runtime"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
)

type Usage struct {
	Percent float64 `json:"percent"`
	Used    uint64  `json:"usedBytes"`
	Total   uint64  `json:"totalBytes"`
}

type LoadAverages struct {
	OneMinute      float64 `json:"oneMinute"`
	FiveMinutes    float64 `json:"fiveMinutes"`
	FifteenMinutes float64 `json:"fifteenMinutes"`
}

type Info struct {
	Hostname          string             `json:"hostname"`
	OS                string             `json:"os"`
	Arch              string             `json:"architecture"`
	ListenAddress     string             `json:"listenAddress"`
	Uptime            *uint64            `json:"uptimeSeconds"`
	CPU               *float64           `json:"cpuPercent"`
	Memory            *Usage             `json:"memory"`
	Disk              *Usage             `json:"dataDisk"`
	LoadAverages      *LoadAverages      `json:"loadAverages"`
	NetworkInterfaces []NetworkInterface `json:"networkInterfaces"`
}

func Inspect(ctx context.Context, dataDir string) Info {
	name, _ := os.Hostname()
	info := Info{Hostname: name, OS: runtime.GOOS, Arch: runtime.GOARCH}
	if uptime, err := host.UptimeWithContext(ctx); err == nil {
		info.Uptime = &uptime
	}
	if usage, err := mem.VirtualMemoryWithContext(ctx); err == nil && usage.Total > 0 {
		info.Memory = &Usage{usage.UsedPercent, usage.Used, usage.Total}
	}
	if usage, err := disk.UsageWithContext(ctx, dataDir); err == nil && usage.Total > 0 {
		info.Disk = &Usage{usage.UsedPercent, usage.Used, usage.Total}
	}
	if samples, err := cpu.PercentWithContext(ctx, 150*time.Millisecond, false); err == nil && len(samples) == 1 {
		info.CPU = &samples[0]
	}
	if ctx.Err() == nil {
		if averages, err := load.AvgWithContext(ctx); err == nil && averages != nil &&
			validLoad(averages.Load1) && validLoad(averages.Load5) && validLoad(averages.Load15) {
			info.LoadAverages = &LoadAverages{
				OneMinute: averages.Load1, FiveMinutes: averages.Load5, FifteenMinutes: averages.Load15,
			}
		}
		info.NetworkInterfaces = inspectNetworkInterfaces(ctx)
	}
	return info
}

func validLoad(value float64) bool {
	return value >= 0 && !math.IsInf(value, 0)
}
