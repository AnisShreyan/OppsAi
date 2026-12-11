package server

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestProcessSnapshotPagination(t *testing.T) {
	snapshot := "48 Ss 155.5 10 Name with spaces\n0 I 0.0 0 kernel_task\nmalformed line\n7 R 1.1 12 test\n31 Z - - defunct\n"
	first := processPage(snapshot, -1, 2)
	if len(first.Processes) != 2 || first.Processes[0].PID != 0 || first.Processes[1].PID != 7 ||
		first.NextAfterPID == nil || *first.NextAfterPID != 7 {
		t.Fatalf("unexpected first page: %+v", first)
	}
	second := processPage(snapshot, *first.NextAfterPID, 2)
	if len(second.Processes) != 2 || second.Processes[0].PID != 31 || second.Processes[1].PID != 48 || second.NextAfterPID != nil {
		t.Fatalf("unexpected second page: %+v", second)
	}
	unavailable := second.Processes[0]
	if unavailable.State != "zombie" || unavailable.CPUPercent != nil || unavailable.MemoryBytes != nil {
		t.Fatalf("invalid unavailable readings: %+v", unavailable)
	}
	info := second.Processes[1]
	if info.Name != "Name with spaces" || info.State != "sleeping" || info.CPUPercent == nil ||
		*info.CPUPercent != 155.5 || info.MemoryBytes == nil || *info.MemoryBytes != 10240 {
		t.Fatalf("failed to decode process details: %+v", info)
	}
	if empty := processPage(snapshot, 48, 2); !reflect.DeepEqual(empty, ProcessPage{Processes: []ProcessInfo{}}) {
		t.Fatalf("expected empty process array, got %+v", empty)
	}
}

func TestProcessSnapshotRejectsInvalidMetrics(t *testing.T) {
	info, ok := parseProcess("55 Uk NaN 18446744073709551615")
	if !ok || info.Name != "" || info.State != "blocked" || info.CPUPercent != nil || info.MemoryBytes != nil {
		t.Fatalf("invalid metrics should be unavailable: %+v", info)
	}
}

func TestProcessInventoryHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := ProcessInventory(ctx, -1, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("inventory with a canceled context returned %v", err)
	}
}
