//go:build linux

package agent

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"github.com/AnisShreyan/OppsAi/internal/platform"
)

func TestDiscoveryParsers(t *testing.T) {
	processes := parseProcesses(" 21 Ss cron nightly\n-4 Z invalid\n100 T bash\nbad\n")
	if len(processes) != 2 || processes[0].Name != "cron nightly (21)" || processes[0].Status != "sleeping" ||
		processes[1].Status != "stopped" || processes[1].Manageable {
		t.Fatalf("unexpected process list: %+v", processes)
	}
	container := strings.Repeat("a", 64) + "\twebsite\texited\n"
	containers := parseContainers(container + "not-an-id\tignored\trunning\n")
	if len(containers) != 1 || containers[0].Name != "website" || containers[0].Status != "exited" || containers[0].Manageable {
		t.Fatalf("unexpected container list: %+v", containers)
	}
}

func TestLinuxCommandOutputLimit(t *testing.T) {
	var buffer cappedBuffer
	if n, err := io.Copy(&buffer, bytes.NewReader(make([]byte, maxCommandOutput*2))); err != nil || n != maxCommandOutput*2 {
		t.Fatalf("failed to consume bounded output: %d, %v", n, err)
	}
	if !buffer.truncated || buffer.body.Len() != maxCommandOutput {
		t.Fatalf("overflow bypassed command output limit: %d", buffer.body.Len())
	}
}

func TestRuntimeInventoryParser(t *testing.T) {
	raw := "LISTEN 0 128 127.0.0.1:8080 0.0.0.0:* users:((\"web\",pid=42,fd=3))\n" +
		"LISTEN 0 64 [::]:443 [::]:*\n"
	listeners := parseListeners(raw)
	if len(listeners) != 2 || listeners[0].PID != 42 || listeners[0].Ports[0] != "127.0.0.1:8080" ||
		listeners[1].PID != 0 || listeners[1].Ports[0] != "[::]:443" {
		t.Fatalf("unexpected listeners: %+v", listeners)
	}
	containers := parseContainers(strings.Repeat("a", 64) + "\tapi\trunning\t127.0.0.1:9000->8080/tcp\tdemo\n")
	if len(containers) != 1 || containers[0].Stack != "demo" || len(containers[0].Ports) != 1 {
		t.Fatalf("unexpected Compose metadata: %+v", containers)
	}
	if all := parseProcessLimit("1 S a\n2 S b\n3 S c\n", 0); len(all) != 3 {
		t.Fatalf("unbounded process parse failed: %+v", all)
	}
	managed := []platform.InventoryItem{{Service: platform.Service{Name: "app", Kind: "podman", Status: "running"}, Ports: []string{"127.0.0.1:9001"}}}
	proxyProcess := []platform.Service{{Name: "docker-proxy (99)", PID: 99, Kind: "process", Status: "sleeping"}}
	items := assembleInventory(t.TempDir(), nil, containers, managed, proxyProcess, []platform.InventoryItem{
		{Service: platform.Service{Name: "127.0.0.1:9000", Kind: "listener", Status: "listening", PID: 99}, Ports: []string{"127.0.0.1:9000"}},
		{Service: platform.Service{Name: "127.0.0.1:9001", Kind: "listener", Status: "listening", PID: 100}, Ports: []string{"127.0.0.1:9001"}},
		{Service: platform.Service{Name: "127.0.0.1:9002", Kind: "listener", Status: "listening", PID: 101}, Ports: []string{"127.0.0.1:9002"}},
	})
	if len(items) != 3 || items[2].Kind != "listener" || items[2].Ports[0] != "127.0.0.1:9002" {
		t.Fatalf("expected deduplicated container listeners and proxy processes, got %+v", items)
	}
}
