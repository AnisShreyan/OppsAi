package deployment

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/AnisShreyan/OppsAi/internal/database"
	"github.com/AnisShreyan/OppsAi/internal/platform"
	"github.com/go-chi/chi/v5"
)

type fakeWorkloadManager struct {
	available bool
	port      int
	lastReq   platform.WorkloadRequest
}

func (f *fakeWorkloadManager) Workload(_ context.Context, req platform.WorkloadRequest) (platform.WorkloadResult, error) {
	f.lastReq = req
	if req.Action == "capabilities" {
		if !f.available {
			return platform.WorkloadResult{}, errors.New("unavailable")
		}
		return platform.WorkloadResult{}, nil
	}
	return platform.WorkloadResult{Active: "REL01", Running: true, Verified: true, Port: f.port}, nil
}

func TestStaticOriginURLAcceptsLoopbackHTTP(t *testing.T) {
	parsed, err := staticOriginURL("http://localhost:18089")
	if err != nil {
		t.Fatalf("expected loopback static origin to parse: %v", err)
	}
	if parsed.Scheme != "http" || parsed.Host != "localhost:18089" {
		t.Fatalf("unexpected parsed origin: %+v", parsed)
	}

	stateDir := t.TempDir()
	if err := os.Chmod(stateDir, 0700); err != nil {
		t.Fatal(err)
	}
	h := Handler{StateDir: stateDir, Origin: "http://localhost:18089"}
	err = h.Validate("http://127.0.0.1:18088")
	if runtime.GOOS == "linux" {
		if err != nil {
			t.Fatalf("expected distinct loopback origin to validate on Linux: %v", err)
		}
	} else if !errors.Is(err, errUnavailable) {
		t.Fatalf("expected errUnavailable on non-Linux platform, got %v", err)
	}

	if err := h.Validate("http://localhost:18089"); !errors.Is(err, errUnavailable) {
		t.Fatalf("expected matching loopback host to fail validation, got %v", err)
	}
	for _, invalid := range []string{"http://localhost", "http://sites.example.org:18089", "http://localhost:18089/p"} {
		if _, err := staticOriginURL(invalid); !errors.Is(err, errUnavailable) {
			t.Fatalf("expected invalid static origin %q to fail, got %v", invalid, err)
		}
	}
}

func TestAutoDeployReportsUnavailable(t *testing.T) {
	h := Handler{}
	url, err := h.AutoDeploy(context.Background(), "p1", "app", "static")
	if err == nil || url != "" {
		t.Fatalf("expected unavailable private state, got (%q, %v)", url, err)
	}
	url, err = h.AutoDeploy(context.Background(), "p1", "app", "compose")
	if !errors.Is(err, errDeploymentRuntime) || url != "" {
		t.Fatalf("expected unsupported compose runtime, got (%q, %v)", url, err)
	}
}

func TestAutoDeployWorkloadsAndDeploymentURL(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "oppsai.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("INSERT INTO projects (id,name,path,runtime,created_at) VALUES(?,?,?,?,?)",
		"API01", "API Service", "api-svc", "python", 1); err != nil {
		t.Fatal(err)
	}

	workloads := &fakeWorkloadManager{available: true, port: 41234}
	h := Handler{DB: db, Origin: "http://localhost:18089", Workloads: workloads}
	h.Init()

	for _, rt := range []string{"node", "go", "python", "rust", "php", "docker", "stack"} {
		liveURL, err := h.AutoDeploy(context.Background(), "API01", "api-svc", rt)
		if err != nil {
			t.Fatalf("runtime %q auto-deploy failed: %v", rt, err)
		}
		if liveURL != "http://api01.localhost:18089/" {
			t.Fatalf("runtime %q expected subdomain live URL, got %q", rt, liveURL)
		}
		if workloads.lastReq.Config == nil || workloads.lastReq.Config.Runtime != rt {
			t.Fatalf("runtime %q config mismatch: %+v", rt, workloads.lastReq)
		}
	}

	r := chi.NewRouter()
	h.Routes(r)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/projects/API01/deployment", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET deployment status %d: %s", rec.Code, rec.Body.String())
	}
	var status struct {
		Active  string `json:"active"`
		Running bool   `json:"running"`
		Port    int    `json:"port"`
		URL     string `json:"url"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if status.Active != "REL01" || !status.Running || status.Port != 41234 || status.URL != "http://api01.localhost:18089/" {
		t.Fatalf("unexpected deployment status JSON: %+v", status)
	}
}
