package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/AnisShreyan/OppsAi/internal/auth"
	"github.com/AnisShreyan/OppsAi/internal/database"
	"github.com/AnisShreyan/OppsAi/internal/system"
)

const localOrigin = "https://panel.example.com"

func TestAuthenticationLifecycle(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "oppsai.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	service := auth.New(db)
	const initial = "first password for tests"
	const replacement = "replacement password for tests"
	if created, err := service.Setup(context.Background(), "owner", initial); err != nil || !created {
		t.Fatalf("setup created=%v err=%v", created, err)
	}
	if created, err := service.Setup(context.Background(), "owner", replacement); err != nil || created {
		t.Fatalf("repeat setup created=%v err=%v", created, err)
	}

	handler := New(Options{Database: db, Auth: service, Origin: localOrigin,
		Overview: func(context.Context) system.Snapshot { return system.Snapshot{Hostname: "test-machine"} },
		Frontend: fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("dashboard")}},
	})
	call := func(method, path, origin, csrf, body string, cookie *http.Cookie, expected int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.RemoteAddr = "127.0.0.1:1234"
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if csrf != "" {
			req.Header.Set("X-CSRF-Token", csrf)
		}
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != expected {
			t.Fatalf("%s %s = %d, expected %d (%s)", method, path, res.Code, expected, res.Body)
		}
		return res
	}
	readSession := func(res *httptest.ResponseRecorder) auth.Session {
		t.Helper()
		var session auth.Session
		if err := json.Unmarshal(res.Body.Bytes(), &session); err != nil || session.CSRF == "" {
			t.Fatalf("invalid session: %v", err)
		}
		return session
	}
	login := `{"username":"owner","password":"` + initial + `"}`
	call("GET", "/", "", "", "", nil, 200)
	call("GET", "/api/overview", "", "", "", nil, 401)
	call("POST", "/api/login", "https://foreign.example", "", ""+login, nil, 403)
	res := call("POST", "/api/login", localOrigin, "", login, nil, 200)
	session := readSession(res)
	cookies := res.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode || cookies[0].Domain != "" {
		t.Fatalf("unexpected cookies %v", cookies)
	}
	cookie := cookies[0]
	call("GET", "/api/overview", localOrigin, "", "", cookie, 200)
	call("PUT", "/api/settings", localOrigin, "incorrect", `{"onboarding":false}`, cookie, 403)
	call("PUT", "/api/settings", localOrigin, session.CSRF, `{"onboarding":false}`, cookie, 200)
	next := readSession(call("GET", "/api/session", localOrigin, "", "", cookie, 200))
	if next.Onboarding || next.CSRF != session.CSRF {
		t.Fatal("session refresh did not preserve correct CSRF/onboarding")
	}

	body := `{"currentPassword":"` + initial + `","newPassword":"` + replacement + `"}`
	res = call("PUT", "/api/password", localOrigin, session.CSRF, body, cookie, 200)
	session = readSession(res)
	call("GET", "/api/session", localOrigin, "", "", cookie, 401)
	cookie = res.Result().Cookies()[0]
	rename := `{"currentPassword":"` + replacement + `","username":"renamed-owner"}`
	res = call("PUT", "/api/username", localOrigin, session.CSRF, rename, cookie, 200)
	session = readSession(res)
	if session.Username != "renamed-owner" {
		t.Fatal("session did not reflect new username")
	}
	call("GET", "/api/session", localOrigin, "", "", cookie, 401)
	cookie = res.Result().Cookies()[0]
	call("POST", "/api/logout", localOrigin, session.CSRF, "", cookie, 204)
	call("GET", "/api/session", localOrigin, "", "", cookie, 401)
	call("POST", "/api/login", localOrigin, "", login, nil, 401)
}
