package monitoring

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/AnisShreyan/OppsAi/internal/audit"
	"github.com/AnisShreyan/OppsAi/internal/database"
	"github.com/AnisShreyan/OppsAi/internal/incidents"
)

func TestHTTPCheckLifecycle(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("INSERT INTO projects VALUES('p1','Test project','app','unknown',0)"); err != nil {
		t.Fatal(err)
	}
	checks := NewHTTPChecks(db, audit.Store{DB: db}, "127.0.0.1:8088")
	for _, invalid := range []checkConfig{{8088, "/health"}, {80, "/health"}, {4000, "//outside"}, {4000, "/health?token=secret"}, {4000, "/../health"}} {
		if checks.validate(invalid) {
			t.Errorf("accepted unsafe endpoint %+v", invalid)
		}
	}

	var status atomic.Int32
	status.Store(http.StatusTemporaryRedirect)
	var redirects atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		redirects.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" || r.Method != http.MethodGet {
			t.Errorf("received unexpected request %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Location", target.URL)
		w.WriteHeader(int(status.Load()))
	}))
	defer service.Close()
	port, err := strconv.Atoi(service.URL[len("http://127.0.0.1:"):])
	if err != nil {
		t.Fatal(err)
	}
	if err := checks.configure(ctx, "p1", &checkConfig{port, "/health"}); err != nil {
		t.Fatal(err)
	}
	incidentsStore := incidents.Store{DB: db}
	sample := func(expectedIncidents int) {
		t.Helper()
		if err := checks.sampleHTTP(ctx); err != nil {
			t.Fatal(err)
		}
		count := incidentsStore.Count(ctx)
		if count == nil || *count != expectedIncidents {
			t.Fatalf("expected %d active incidents, got %v", expectedIncidents, count)
		}
	}
	sample(0)
	sample(1)
	sample(1)
	if redirects.Load() != 0 {
		t.Fatal("health checker followed a redirect")
	}
	stale, err := checks.targets(ctx)
	if err != nil || len(stale) != 1 {
		t.Fatalf("load checks: %v, %v", stale, err)
	}
	status.Store(http.StatusNoContent)
	sample(0)
	sample(0)
	if err := checks.configure(ctx, "p1", nil); err != nil {
		t.Fatal(err)
	}
	if err := checks.recordHTTP(ctx, stale[0], http.StatusInternalServerError); err != nil {
		t.Fatal(err)
	}
	sample(0)
}
