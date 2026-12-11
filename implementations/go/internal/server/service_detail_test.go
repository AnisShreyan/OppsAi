package server

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestInspectSystemdService(t *testing.T) {
	const name = `worker@one\x2dtwo.service`
	const runtime = name + " loaded active running Worker\nmissing.service not-found failed failed Missing\n"
	const installed = "worker@.service disabled enabled\n"
	const properties = `Id=` + name + `
Description=Worker with key=value
LoadState=loaded
ActiveState=active
SubState=running
MainPID=42
TasksCurrent=3
MemoryCurrent=1048576
CPUUsageNSec=1500000000
Environment=PASSWORD=private
ExecStart=/private/executable
`
	for _, tt := range []struct {
		name string
		show bool
		want string
		err  error
	}{
		{name, true, `{"name":"worker@one\\x2dtwo.service","description":"Worker with key=value","loadState":"loaded","activeState":"active","subState":"running","mainPid":42,"tasksCurrent":3,"memoryBytes":1048576,"cpuTimeSeconds":1.5}`, nil},
		{"worker@.service", false, `{"name":"worker@.service","unitFileState":"disabled"}`, nil},
		{"missing.service", false, `{"name":"missing.service","description":"Missing","loadState":"not-found","activeState":"failed","subState":"failed"}`, nil},
		{"unknown.service", false, "", ErrServiceNotFound},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var calls int
			run := func(_ context.Context, path string, args ...string) ([]byte, error) {
				if path != "/usr/bin/systemctl" {
					t.Fatalf("unexpected executable: %q", path)
				}
				calls++
				switch calls {
				case 1:
					if !slices.Contains(args, "list-units") {
						t.Fatalf("unexpected discovery command %v", args)
					}
					return []byte(runtime), nil
				case 2:
					if !slices.Contains(args, "list-unit-files") {
						t.Fatalf("unexpected discovery command %v", args)
					}
					return []byte(installed), nil
				default:
					want := []string{"--system", "--no-pager", "--no-ask-password", "--all",
						"--property=Id,Description,LoadState,ActiveState,SubState,UnitFileState,MainPID,TasksCurrent,MemoryCurrent,CPUUsageNSec",
						"--", "show", tt.name}
					if !tt.show || calls != 3 || !slices.Equal(args, want) {
						t.Fatalf("unexpected detail command %v", args)
					}
					return []byte(properties), nil
				}
			}
			got, err := inspectSystemdService(t.Context(), tt.name, "/usr/bin/systemctl", run)
			if !errors.Is(err, tt.err) {
				t.Fatalf("inspection returned %v, want %v", err, tt.err)
			}
			if tt.err != nil {
				return
			}
			encoded, err := json.Marshal(got)
			if err != nil || string(encoded) != tt.want {
				t.Fatalf("detail JSON = %s (%v), want %s", encoded, err, tt.want)
			}
		})
	}
}

func TestParseSystemdServiceDetailUnavailableCounters(t *testing.T) {
	detail := SystemServiceDetail{SystemService: SystemService{Name: "inactive.service"}}
	const output = "Id=inactive.service\nLoadState=loaded\nMainPID=0\nTasksCurrent=0\nMemoryCurrent=18446744073709551615\nCPUUsageNSec=[not set]\n"
	got, err := parseSystemdServiceDetail(detail, output)
	if err != nil || got.MainPID != nil || got.TasksCurrent == nil || *got.TasksCurrent != 0 || got.MemoryBytes != nil || got.CPUTimeSeconds != nil {
		t.Fatalf("unexpected counters: %+v (%v)", got, err)
	}
	if _, err := parseSystemdServiceDetail(detail, "Id=other.service\nLoadState=loaded\n"); err == nil {
		t.Fatal("accepted another service's properties")
	}
}

func TestSystemdServiceNames(t *testing.T) {
	for _, name := range []string{"ssh.service", "worker@.service", "worker@a@b.service", `worker@db\x2d1.service`, "--option.service", strings.Repeat("a", 247) + ".service"} {
		if !isServiceName(name) {
			t.Errorf("rejected valid name %q", name)
		}
	}
	for _, name := range []string{"", ".service", "@.service", "network.target", "/tmp/test.service", "*.service", "x?.service", "[ab].service", "a b.service", strings.Repeat("a", 248) + ".service"} {
		if _, err := ServiceDetail(t.Context(), name); !errors.Is(err, ErrInvalidServiceName) {
			t.Errorf("invalid name %q returned %v", name, err)
		}
	}
}
