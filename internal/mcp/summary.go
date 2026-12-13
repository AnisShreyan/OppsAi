package mcp

import (
	"context"
	"encoding/json"

	"github.com/AnisShreyan/OppsAi/internal/system"
)

const SummaryTool = "server_summary"

type Summary struct {
	Snapshot func(context.Context) system.Snapshot
}

func (t Summary) Schema() map[string]any {
	return map[string]any{
		"name": SummaryTool, "description": "Read current OppsAi resource utilization and counts. The values are observational.",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false},
	}
}

func (t Summary) Call(ctx context.Context, name string, args json.RawMessage) (string, bool) {
	var fields map[string]json.RawMessage
	if name != SummaryTool || json.Unmarshal(args, &fields) != nil || fields == nil || len(fields) != 0 {
		return "Unknown tool or invalid arguments.", false
	}
	snapshot := t.Snapshot(ctx)
	// Hostnames and service names are excluded from diagnostic tool output.
	data, err := json.Marshal(struct {
		CPU, RAM, Disk                             *float64
		RunningServices, Projects, ActiveIncidents *int
	}{snapshot.CPUPercent, snapshot.RAMPercent, snapshot.DiskPercent, snapshot.RunningServices, snapshot.Projects, snapshot.ActiveIncidents})
	if err != nil {
		return "Server metrics unavailable.", false
	}
	return string(data), true
}
