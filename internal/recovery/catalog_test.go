package recovery

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/AnisShreyan/OppsAi/internal/platform"
	"github.com/go-chi/chi/v5"
)

type catalogFixture struct {
	fakeServices
	marker string
}

func (f *catalogFixture) InspectService(ctx context.Context, unit string) (platform.ServiceDiagnostic, error) {
	if _, err := os.Stat(f.marker); err == nil {
		f.service.Status, f.service.PID = "active", 100
	}
	return f.fakeServices.InspectService(ctx, unit)
}

func TestCatalogRepairRequiresApprovalAndVerifiesFault(t *testing.T) {
	for _, clearsFault := range []bool{true, false} {
		name := "fault persists"
		if clearsFault {
			name = "fault clears"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			marker, fault := filepath.Join(dir, "ran"), filepath.Join(dir, "fault")
			if err := os.WriteFile(fault, nil, 0600); err != nil {
				t.Fatal(err)
			}
			command := []string{"/usr/bin/touch", marker}
			if clearsFault {
				script := filepath.Join(dir, "repair")
				if err := os.WriteFile(script, []byte("#!/bin/sh\n/bin/rm -- \"$1\" && /usr/bin/touch -- \"$2\"\n"), 0700); err != nil {
					t.Fatal(err)
				}
				command = []string{script, fault, marker}
			}
			check := []string{"/bin/test", "!", "-e", fault}
			unit := "example.service"
			manager := &catalogFixture{fakeServices: fakeServices{service: platform.Service{Name: unit, Kind: "systemd", Status: "failed", Manageable: true}}, marker: marker}
			h := New(manager, func(context.Context, string) (string, bool, error) {
				return "service/" + unit, true, nil
			}, func(r *http.Request) (string, error) {
				return r.Header.Get("Test-Session"), nil
			}, func(*http.Request, string, string, string) error { return nil })
			h.catalog = []CatalogRepair{{Unit: unit, Match: "invalid cache", Command: command, Check: check}}
			h.SetLogReader(func(context.Context, string) (string, error) { return "invalid cache", nil })
			h.SetDiagnosis(func(context.Context, string, map[string]any) (string, error) {
				return `{"unit":"example.service","action":"observe","diagnosis":"Cache invalid."}`, nil
			})
			router := chi.NewRouter()
			h.Routes(router)
			resp := request(t, router, "/incidents/one/recovery", `{"diagnose":true}`, "session")
			var plan planResponse
			if err := json.Unmarshal(resp.Body.Bytes(), &plan); err != nil || resp.Code != 200 || plan.Repair == nil ||
				!reflect.DeepEqual(plan.Repair.Command, command) || !reflect.DeepEqual(plan.Repair.Check, check) {
				t.Fatalf("unexpected plan: %d %s", resp.Code, resp.Body)
			}
			path := "/incidents/one/recovery/" + plan.ID + "/approve"
			if response := request(t, router, path, `{"confirmed":true}`, "other"); response.Code != 409 {
				t.Fatalf("wrong session: %d", response.Code)
			}
			if response := request(t, router, path, `{"confirmed":false}`, "session"); response.Code != 400 {
				t.Fatalf("missing confirmation: %d", response.Code)
			}
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Fatal("repair ran before approval")
			}
			resp = request(t, router, path, `{"confirmed":true}`, "session")
			var outcome result
			if err := json.Unmarshal(resp.Body.Bytes(), &outcome); err != nil || (outcome.Status == "verified") != clearsFault || (resp.Code == 200) != clearsFault {
				t.Fatalf("unexpected outcome: %d %s", resp.Code, resp.Body)
			}
			if _, err := os.Stat(marker); err != nil || manager.changes != 0 {
				t.Fatalf("expected catalog command without restart: %v", err)
			}
			if response := request(t, router, path, `{"confirmed":true}`, "session"); response.Code != 409 {
				t.Fatalf("replayed approval: %d", response.Code)
			}
		})
	}
}
