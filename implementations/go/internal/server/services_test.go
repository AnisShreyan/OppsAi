package server

import (
	"context"
	"errors"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestDiscoverSystemdServices(t *testing.T) {
	const loaded = `ssh.service loaded active running OpenBSD Secure Shell server
backup.service loaded inactive dead Run local backups
● missing.service not-found failed failed Missing service
network.target loaded active active Network
`
	const installed = `ssh.service enabled disabled
backup.service static -
example@.service disabled enabled
removed.service masked -
network.target static -
`
	want := []SystemService{
		{Name: "backup.service", Description: "Run local backups", LoadState: "loaded", ActiveState: "inactive", SubState: "dead", UnitFileState: "static"},
		{Name: "example@.service", UnitFileState: "disabled"},
		{Name: "missing.service", Description: "Missing service", LoadState: "not-found", ActiveState: "failed", SubState: "failed"},
		{Name: "removed.service", UnitFileState: "masked"},
		{Name: "ssh.service", Description: "OpenBSD Secure Shell server", LoadState: "loaded", ActiveState: "active", SubState: "running", UnitFileState: "enabled"},
	}
	calls := 0
	run := func(_ context.Context, path string, args ...string) ([]byte, error) {
		t.Helper()
		if path != "/usr/bin/systemctl" {
			t.Fatalf("unexpected executable: %q", path)
		}
		calls++
		options := []string{"--system", "--type=service", "--no-pager", "--no-legend", "--no-ask-password", "--plain", "--full"}
		switch calls {
		case 1:
			if !slices.Equal(args, append(options, "list-units", "--all")) {
				t.Fatalf("unexpected runtime query: %v", args)
			}
			return []byte(loaded), nil
		case 2:
			if !slices.Equal(args, append(options, "list-unit-files", "*.service")) {
				t.Fatalf("unexpected installed service query: %v", args)
			}
			return []byte(installed), nil
		default:
			t.Fatalf("unexpected invocation: %v", args)
			return nil, nil
		}
	}
	got, err := discoverSystemdServices(t.Context(), "/usr/bin/systemctl", run)
	if err != nil || calls != 2 || !slices.Equal(got, want) {
		t.Fatalf("discovered %v after %d calls: %v; want %v", got, calls, err, want)
	}
}

func TestSystemdInventoryErrors(t *testing.T) {
	const installed = "example.service enabled -"
	if _, err := mergeSystemdServices(t.Context(), "example.service loaded", installed); err == nil {
		t.Fatal("incomplete runtime row was accepted")
	}
	if _, err := mergeSystemdServices(t.Context(), "", "example.service"); err == nil {
		t.Fatal("incomplete unit file row was accepted")
	}
	got, err := mergeSystemdServices(t.Context(), "", "")
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("expected an empty inventory, got %v: %v", got, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := mergeSystemdServices(ctx, "", installed); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled merge returned %v", err)
	}

	busErr := errors.New("system manager unavailable")
	run := func(_ context.Context, _ string, args ...string) ([]byte, error) {
		if !slices.Contains(args, "list-units") {
			t.Fatal("ran another query after the manager failed")
		}
		return nil, busErr
	}
	if _, err := discoverSystemdServices(t.Context(), "/usr/bin/systemctl", run); !errors.Is(err, busErr) {
		t.Fatalf("failed systemctl command returned %v", err)
	}
}

func TestServiceInventoryOnSystemdHost(t *testing.T) {
	if runtime.GOOS != "linux" {
		if _, err := ServiceInventory(t.Context()); !errors.Is(err, ErrServiceDiscoveryUnsupported) {
			t.Fatalf("non-Linux service inventory returned %v", err)
		}
		return
	}
	if _, err := os.Stat("/run/systemd/system"); err != nil {
		t.Skip("a running systemd system manager is required for live discovery")
	}
	services, err := ServiceInventory(t.Context())
	if err != nil || len(services) == 0 {
		t.Fatalf("local systemd discovery returned %d services: %v", len(services), err)
	}
	for _, service := range services {
		if !strings.HasSuffix(service.Name, ".service") {
			t.Fatalf("non-service unit returned: %q", service.Name)
		}
	}
	for _, service := range services {
		if service.LoadState == "loaded" && service.SubState == "running" {
			detail, err := ServiceDetail(t.Context(), service.Name)
			if err != nil || detail.Name != service.Name || detail.LoadState == "" {
				t.Fatalf("local systemd detail returned %+v: %v", detail, err)
			}
			return
		}
	}
	t.Skip("a loaded running service is required for live detail inspection")
}
