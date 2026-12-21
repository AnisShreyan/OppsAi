//go:build linux

package projects

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AnisShreyan/OppsAi/internal/api"
	"github.com/AnisShreyan/OppsAi/internal/auth"
	"github.com/AnisShreyan/OppsAi/internal/database"
	"github.com/go-chi/chi/v5"
)

func TestDraftJobAcrossRequests(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "oppsai.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	authService := auth.New(db)
	const password = "password for draft job test"
	const origin = "https://dashboard.example.com"
	ctx := context.Background()
	if _, err := authService.Setup(ctx, "owner", password); err != nil {
		t.Fatal(err)
	}
	sessionRequest := func() (*http.Cookie, string) {
		t.Helper()
		token, session, err := authService.Login(ctx, "owner", password)
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		auth.SetCookie(rec, token, session)
		return rec.Result().Cookies()[0], session.CSRF
	}
	owner, csrf := sessionRequest()
	other, otherCSRF := sessionRequest()
	release := make(chan struct{})
	canceled := make(chan struct{}, 1)
	jobs := (Handler{
		AIConnected: func() bool { return true },
		Generate: func(ctx context.Context, prompt string, _ map[string]any) (string, error) {
			if strings.HasSuffix(prompt, "cancel this draft") {
				<-ctx.Done()
				canceled <- struct{}{}
				return "", ctx.Err()
			}
			select {
			case <-release:
				return `{"files":[{"path":"index.html","content":"<p>Draft</p>"}]}`, nil
			case <-ctx.Done():
				return "", ctx.Err()
			}
		},
	}).DraftJobs(ctx)
	defer jobs.Close()
	router := api.New(api.Options{Database: db, Auth: authService, Origin: origin, Register: func(router chi.Router) {
		jobs.Routes(router)
	}})
	call := func(method, path, body string, cookie *http.Cookie, csrf string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", csrf)
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	const endpoint = "/api/projects/draft/jobs"
	start := func(brief string) string {
		t.Helper()
		requestContext, cancel := context.WithCancel(ctx)
		defer cancel()
		req := httptest.NewRequestWithContext(requestContext, http.MethodPost, endpoint, strings.NewReader(`{"kind":"static","brief":"`+brief+`"}`))
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", csrf)
		req.AddCookie(owner)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		var payload struct{ ID string }
		if rec.Code != http.StatusAccepted || json.Unmarshal(rec.Body.Bytes(), &payload) != nil || payload.ID == "" {
			t.Fatalf("job submission: %d %s", rec.Code, rec.Body)
		}
		return endpoint + "/" + payload.ID
	}
	job := start("make a static site")
	if rec := call(http.MethodGet, job, "", owner, csrf); rec.Code != http.StatusAccepted {
		t.Fatalf("job did not survive request cancellation: %d %s", rec.Code, rec.Body)
	}
	if rec := call(http.MethodGet, job, "", other, otherCSRF); rec.Code != http.StatusNotFound {
		t.Fatalf("other session could read the job: %d", rec.Code)
	}
	if rec := call(http.MethodDelete, job, "", other, otherCSRF); rec.Code != http.StatusNoContent {
		t.Fatalf("delete from other session should reveal nothing: %d", rec.Code)
	}
	close(release)
	deadline := time.Now().Add(2 * time.Second)
	for {
		rec := call(http.MethodGet, job, "", owner, csrf)
		if rec.Code == http.StatusOK && strings.Contains(rec.Body.String(), "index.html") {
			break
		}
		if rec.Code != http.StatusAccepted || time.Now().After(deadline) {
			t.Fatalf("job result: %d %s", rec.Code, rec.Body)
		}
		time.Sleep(10 * time.Millisecond)
	}
	job = start("cancel this draft")
	if rec := call(http.MethodDelete, job, "", owner, csrf); rec.Code != http.StatusNoContent {
		t.Fatalf("cancel failed: %d", rec.Code)
	}
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("cancel did not reach the generator")
	}
}
