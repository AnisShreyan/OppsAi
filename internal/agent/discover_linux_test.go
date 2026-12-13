//go:build linux

package agent

import (
	"bytes"
	"io"
	"strings"
	"testing"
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
