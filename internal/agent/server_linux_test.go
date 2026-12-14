//go:build linux

package agent

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestTypedAgentRequestValidation(t *testing.T) {
	for _, request := range []request{
		{Op: "shell", Action: "id"}, {Op: "logs", Unit: "--all"}, {Op: "change", Unit: "ssh.service;whoami", Action: "restart"},
		{Op: "change", Unit: "valid.service", Action: "restart", Path: "."},
		{Op: "change", Unit: "valid.service", Action: "edit"},
		{Op: "terminal", Path: "/etc"}, {Op: "terminal", Path: "project/../outside"},
	} {
		if validRequest(request) {
			t.Errorf("unexpectedly accepted %+v", request)
		}
	}
	for _, unit := range []string{"ssh.service", "systemd-journald.service", "oppsai-agent.service", "getty@tty1.service"} {
		if !criticalUnit(unit) {
			t.Errorf("critical unit %q not detected", unit)
		}
	}
	adapter := systemd{units: map[string]bool{"example.service": true}}
	if err := adapter.Change(context.Background(), "example.service", "edit"); !errors.Is(err, ErrForbidden) {
		t.Errorf("unrecognized action returned %v", err)
	}
	if err := adapter.Change(context.Background(), "unknown.service", "restart"); !errors.Is(err, ErrForbidden) {
		t.Errorf("unit outside the allowlist returned %v", err)
	}
}

func TestLinuxPeerAndPTY(t *testing.T) {
	if os.Getenv("OPPSAI_LINUX_TEST_USERS") != "1" {
		t.Skip("requires disposable Linux with manually provisioned test accounts")
	}
	dashboard, err := getIdentity("oppsai")
	if err != nil {
		t.Fatal(err)
	}
	terminal, err := getIdentity("oppsai-shell")
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.MkdirTemp("/run", "oppsai-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	if err := os.Chmod(root, 0755); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	executable, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	execDir, err := os.MkdirTemp("/var/tmp", "oppsai-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(execDir)
	if err := os.Chmod(execDir, 0755); err != nil {
		t.Fatal(err)
	}
	helper := filepath.Join(execDir, "test-bin")
	if err := os.WriteFile(helper, executable, 0755); err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(root, "example")
	if err := os.Mkdir(project, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	socket := filepath.Join(root, "agent.sock")
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	serverResult := make(chan error, 1)
	go func() {
		serverResult <- Serve(ctx, Config{
			Socket: socket, DashboardUser: "oppsai", TerminalUser: "oppsai-shell", TerminalGroup: "oppsai-projects",
			ProjectRoot: root,
		})
	}()
	for {
		if _, err := os.Stat(socket); err == nil {
			break
		}
		select {
		case err := <-serverResult:
			t.Fatalf("agent failed to start: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(25 * time.Millisecond):
		}
	}
	socketMode, err := os.Stat(socket)
	if err != nil || socketMode.Mode().Perm() != 0660 {
		t.Fatalf("unsafe socket mode %v: %v", socketMode, err)
	}
	// Root can reach the socket inode. The service still requires the exact
	// provisioned dashboard UID at the protocol boundary.
	conn, err := net.Dial("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.SetDeadline(time.Now().Add(time.Second))
	_ = writeMessage(conn, request{Op: "services"})
	var rejected response
	if err := readMessage(conn, &rejected, 4096); err == nil {
		t.Error("non-dashboard peer received an agent response")
	}
	_ = conn.Close()

	child := exec.CommandContext(ctx, helper, "-test.run=^TestLinuxDashboardHelper$")
	child.Env = []string{"PATH=/usr/bin:/bin", "OPPSAI_TEST_SOCKET=" + socket,
		"OPPSAI_TEST_EXPECT=" + fmt.Sprintf("UID=%d CWD=%s SIZE=30 100", terminal.uid, project)}
	child.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: dashboard.uid, Gid: dashboard.gid}}
	output, err := child.CombinedOutput()
	if err != nil {
		t.Fatalf("dashboard client failed: %v\n%s", err, output)
	}
	match := regexp.MustCompile(`PTY_PIDS=(\d+) (\d+)`).FindStringSubmatch(string(output))
	if match == nil {
		t.Fatalf("missing shell and background job PIDs: %s", output)
	}
	for _, value := range match[1:] {
		pid, err := strconv.Atoi(value)
		if err != nil {
			t.Fatal(err)
		}
		for {
			stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
			if errors.Is(err, os.ErrNotExist) || (err == nil && strings.Contains(string(stat), ") Z ")) {
				break
			}
			select {
			case <-ctx.Done():
				t.Fatalf("terminal process %d survived disconnect: %v", pid, err)
			case <-time.After(25 * time.Millisecond):
			}
		}
	}
	cancel()
	if err := <-serverResult; err != nil {
		t.Fatal(err)
	}
}

func TestLinuxDashboardHelper(t *testing.T) {
	socket := os.Getenv("OPPSAI_TEST_SOCKET")
	if socket == "" {
		t.Skip("only runs inside the disposable Linux integration process")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	client := NewClient(socket)
	for _, path := range []string{"escape", "missing"} {
		conn, err := client.Terminal(ctx, path)
		if conn != nil {
			_ = conn.Close()
		}
		if !errors.Is(err, ErrForbidden) {
			t.Fatalf("terminal accepted %q: %v", path, err)
		}
	}
	conn, err := client.Terminal(ctx, "example")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	size := binary.BigEndian.AppendUint16(nil, 30)
	size = binary.BigEndian.AppendUint16(size, 100)
	if err := WriteFrame(conn, FrameResize, size); err != nil {
		t.Fatal(err)
	}
	command := "sleep 60 & printf 'UID=%s CWD=%s SIZE=%s\\nPIDS=%s %s\\n' \"$(id -u)\" \"$PWD\" \"$(stty size)\" \"$$\" \"$!\"\n"
	if err := WriteFrame(conn, FrameInput, []byte(command)); err != nil {
		t.Fatal(err)
	}
	var output strings.Builder
	pids := regexp.MustCompile(`PIDS=(\d+ \d+)\r?\n`)
	for output.Len() < 32768 {
		kind, body, err := ReadFrame(conn)
		if err != nil || kind != FrameOutput {
			t.Fatalf("PTY output %q, error %v", output.String(), err)
		}
		_, _ = output.Write(body)
		if match := pids.FindStringSubmatch(output.String()); match != nil && strings.Contains(output.String(), os.Getenv("OPPSAI_TEST_EXPECT")) {
			fmt.Printf("PTY_PIDS=%s\n", match[1])
			return
		}
	}
	t.Fatalf("expected non-root UID, project working directory and terminal size, got %q", output.String())
}
