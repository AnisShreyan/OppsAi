package ai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AnisShreyan/OppsAi/internal/api"
	"github.com/AnisShreyan/OppsAi/internal/audit"
	"github.com/AnisShreyan/OppsAi/internal/auth"
	"github.com/AnisShreyan/OppsAi/internal/database"
	"github.com/go-chi/chi/v5"
)

const mockAppServer = `#!/bin/sh
set -eu
[ "$1 $2 $3 $4" = "app-server --listen stdio:// --strict-config" ]
[ "$8" = 'default_permissions="oppsai_diagnostics"' ]
case "$*" in
  *'permissions.oppsai_diagnostics.network.enabled=false'*'features.shell_tool=false'*) ;;
  *) exit 1 ;;
esac
[ "$PATH" = "/usr/local/bin:/usr/bin:/bin" ]
[ "$HOME" = "$CODEX_HOME" ]
[ "$PWD" -ef "${HOME%/*}/codex-work" ]
state=${HOME%/*}
scenario=$(cat "$state/scenario")
account=null
[ ! -f "$HOME/auth.json" ] || account='{"type":"chatgpt"}'
while IFS= read -r line; do
  id=$(printf '%s\n' "$line" | sed -n 's/^{"id":\([0-9]*\),.*/\1/p')
  case "$line" in
    *'"method":"initialize"'*)
      printf '{"id":%s,"result":{}}\n' "$id" ;;
    *'"method":"account/login/start"'*'"type":"apiKey"'*)
      [ "$6" = 'cli_auth_credentials_store="ephemeral"' ]
      [ ! -f "$HOME/auth.json" ]
      account='{"type":"apiKey"}'
      printf '{"id":%s,"result":{"type":"apiKey"}}\n' "$id" ;;
    *'"method":"account/login/start"'*'"type":"chatgptDeviceCode"'*)
      [ "$6" = 'cli_auth_credentials_store="file"' ]
      url=https://auth.openai.com/codex/device
      [ "$scenario" != bad-url ] || url=https://auth.openai.com.evil.test/codex/device
      printf '{"id":%s,"result":{"type":"chatgptDeviceCode","loginId":"login-id","verificationUrl":"%s","userCode":"ABCD-1234"}}\n' "$id" "$url"
      case "$scenario" in
        declined)
          printf '{"method":"account/login/completed","params":{"loginId":"login-id","success":false,"error":"provider secret"}}\n' ;;
        success|unauthorized|usage|reject-*)
          umask 077
          printf '{}\n' > "$HOME/auth.json"
          account='{"type":"chatgpt"}'
          printf '{"method":"account/login/completed","params":{"loginId":"old-login","success":false}}\n'
          printf '{"method":"account/login/completed","params":{"loginId":"login-id","success":true}}\n' ;;
      esac ;;
    *'"method":"account/rateLimits/read"'*)
      [ "$account" = '{"type":"chatgpt"}' ]
      printf '{"id":%s,"result":{"rateLimits":{"limitId":"codex","primary":{"usedPercent":0}},"rateLimitsByLimitId":{"codex":{"primary":{"usedPercent":0,"windowDurationMins":300,"resetsAt":1797242400},"secondary":{"usedPercent":35,"windowDurationMins":10080}},"codex-mini":{"limitName":"Mini","primary":{"usedPercent":12,"windowDurationMins":60}}}}}\n' "$id" ;;
    *'"method":"model/list"'*)
      printf '{"id":%s,"result":{"data":[{"id":"o4-mini","model":"o4-mini","displayName":"o4-mini","description":"Fast reasoning","isDefault":false,"defaultReasoningEffort":"medium","supportedReasoningEfforts":[{"reasoningEffort":"low","description":"Quick"},{"reasoningEffort":"high","description":"Thorough"}]},{"id":"gpt-5-codex","model":"gpt-5-codex","displayName":"GPT-5 Codex","description":"Default coding model","isDefault":true,"defaultReasoningEffort":"medium","supportedReasoningEfforts":[{"reasoningEffort":"medium","description":"Balanced"}]},{"id":"secret-hidden","model":"secret-hidden","displayName":"Hidden","description":"","hidden":true,"isDefault":false,"defaultReasoningEffort":"low","supportedReasoningEfforts":[]}],"nextCursor":null}}\n' "$id" ;;
    *'"method":"account/read"'*)
      printf '{"id":%s,"result":{"account":%s}}\n' "$id" "$account" ;;
    *'"method":"account/login/cancel"'*'"loginId":"login-id"'*)
      : > "$state/cancelled"
      printf '{"id":%s,"result":{"status":"canceled"}}\n' "$id" ;;
    *'"method":"account/logout"'*)
      : > "$state/logged-out"
      printf '{"id":%s,"result":{}}\n' "$id" ;;
    *'"method":"thread/start"'*'"ephemeral":true'*'"permissions":"oppsai_diagnostics"'*)
      if [ "$scenario" = "reject-thread" ]; then
        scenario=success
        printf '{"id":%s,"error":{"code":-32602,"message":"private provider details"}}\n' "$id"
        continue
      fi
      printf '{"id":%s,"result":{"thread":{"id":"thread-id"}}}\n' "$id" ;;
    *'"method":"turn/start"'*'"permissions":"oppsai_diagnostics"'*)
      if [ "$scenario" = "reject-turn" ]; then
        scenario=success
        printf '{"id":%s,"error":{"code":-32602,"message":"private provider details"}}\n' "$id"
        continue
      fi
      printf '{"id":%s,"result":{"turn":{"id":"turn-id"}}}\n' "$id"
      printf '{"method":"item/commandExecution/requestApproval","id":"denied","params":{}}\n'
      IFS= read -r decision
      [ "$decision" = '{"id":"denied","result":{"decision":"decline"}}' ]
      case "$scenario" in
        unauthorized) error='"unauthorized"' ;;
        usage) error='{"usageLimitExceeded":{"limit":"codex"}}' ;;
        *)
          printf '{"method":"item/agentMessage/delta","params":{"threadId":"thread-id","turnId":"turn-id","delta":"Advisory response"}}\n'
          printf '{"method":"thread/tokenUsage/updated","params":{"threadId":"thread-id","turnId":"turn-id","tokenUsage":{"last":{"inputTokens":120,"cachedInputTokens":40,"outputTokens":55,"reasoningOutputTokens":10,"totalTokens":175},"modelContextWindow":200000}}}\n'
          printf '{"method":"turn/completed","params":{"threadId":"thread-id","turn":{"id":"turn-id","status":"completed"}}}\n'
          continue ;;
      esac
      printf '{"method":"turn/completed","params":{"threadId":"thread-id","turn":{"id":"turn-id","status":"failed","error":{"codexErrorInfo":%s}}}}\n' "$error" ;;
  esac
done
`

func mockCodex(t *testing.T, scenario string) *Codex {
	t.Helper()
	dir := t.TempDir()
	binary := filepath.Join(dir, "codex")
	if err := os.WriteFile(binary, []byte(mockAppServer), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "scenario"), []byte(scenario), 0600); err != nil {
		t.Fatal(err)
	}
	c := &Codex{Binary: binary, Directory: filepath.Join(dir, "codex-work"), AuthDir: filepath.Join(dir, "codex-home"),
		checkRuntime: func() bool { return true }}
	t.Cleanup(c.Close)
	return c
}

func waitForStatus(t *testing.T, c *Codex, check func(Status) bool) Status {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		status := c.Status()
		if check(status) {
			return status
		}
		if time.Now().After(deadline) {
			t.Fatalf("unexpected status: %+v", status)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestPersonalLoginTurnRestoreDisconnect(t *testing.T) {
	c := mockCodex(t, "success")
	ctx, cancel := context.WithCancel(context.Background())
	login, err := c.StartPersonalLogin(ctx)
	cancel()
	if err != nil || login.UserCode != "ABCD-1234" {
		t.Fatalf("start: %+v, %v", login, err)
	}
	status := waitForStatus(t, c, func(s Status) bool { return s.Connected })
	if status.AccountType != "chatgpt" || status.PendingLogin != nil {
		t.Fatalf("connected status: %+v", status)
	}
	var events []Event
	if err := c.Turn(context.Background(), "Summarize host health", "", func(event Event) error {
		events = append(events, event)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(events) != 4 || events[0].ThreadID != "thread-id" || events[1].Text != "Advisory response" ||
		events[2].Type != "usage" || events[2].Usage == nil || events[2].Usage.TotalTokens != 175 || events[3].Type != "done" {
		t.Fatalf("turn events: %+v", events)
	}
	if !c.Status().InferenceVerified {
		t.Fatal("successful turn did not verify inference")
	}

	c.Close()
	credentials := filepath.Join(c.AuthDir, "auth.json")
	if info, err := os.Stat(credentials); err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("shutdown credentials: %v, %v", info, err)
	}
	restored := &Codex{Binary: c.Binary, Directory: c.Directory, AuthDir: c.AuthDir, checkRuntime: c.checkRuntime}
	t.Cleanup(restored.Close)
	restored.Restore(context.Background())
	if status := restored.Status(); !status.Connected || status.AccountType != "chatgpt" || status.InferenceVerified {
		t.Fatalf("restored status: %+v", status)
	}
	restored.Disconnect()
	if _, err := os.Stat(credentials); !os.IsNotExist(err) {
		t.Fatalf("credentials left after disconnect: %v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(c.AuthDir), "logged-out")); err != nil {
		t.Fatalf("missing account/logout: %v", err)
	}
	if restored.Connected() {
		t.Fatal("still connected after disconnect")
	}
}

func TestPersonalLoginFailures(t *testing.T) {
	t.Run("declined", func(t *testing.T) {
		c := mockCodex(t, "declined")
		if _, err := c.StartPersonalLogin(context.Background()); err != nil {
			t.Fatal(err)
		}
		s := waitForStatus(t, c, func(s Status) bool { return s.LoginError != "" })
		if s.Connected || s.PendingLogin != nil || !strings.Contains(s.LoginError, "declined") || strings.Contains(s.LoginError, "provider secret") {
			t.Fatalf("declined status: %+v", s)
		}
	})
	t.Run("cancel", func(t *testing.T) {
		c := mockCodex(t, "pending")
		if _, err := c.StartPersonalLogin(context.Background()); err != nil {
			t.Fatal(err)
		}
		c.CancelPersonalLogin()
		if s := c.Status(); s.PendingLogin != nil || s.Connected || s.LoginError != "" {
			t.Fatalf("cancelled status: %+v", s)
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(c.AuthDir), "cancelled")); err != nil {
			t.Fatalf("missing account/login/cancel: %v", err)
		}
	})
	t.Run("bad URL", func(t *testing.T) {
		c := mockCodex(t, "bad-url")
		if _, err := c.StartPersonalLogin(context.Background()); err != errPersonalReply {
			t.Fatalf("start: %v", err)
		}
		if s := c.Status(); s.PendingLogin != nil || s.Connected {
			t.Fatalf("invalid challenge was published: %+v", s)
		}
	})
}

func TestDeviceChallengeValidation(t *testing.T) {
	for _, login := range []PendingLogin{
		{"http://auth.openai.com/codex/device", "CODE-1"},
		{"https://auth.openai.com@evil.test/", "CODE-1"},
		{"https://evil.test@auth.openai.com/", "CODE-1"},
		{"https://auth.openai.com/", strings.Repeat("A", 33)},
		{"https://auth.openai.com/", "CODE-Ü"},
		{"https://auth.openai.com/", "CODE 1"},
	} {
		if validDeviceChallenge(login) {
			t.Errorf("accepted invalid challenge: %+v", login)
		}
	}
}

func TestAPIKeyReplacesPersonalLogin(t *testing.T) {
	for _, scenario := range []string{"pending", "success"} {
		t.Run(scenario, func(t *testing.T) {
			c := mockCodex(t, scenario)
			ctx := context.Background()
			if _, err := c.StartPersonalLogin(ctx); err != nil {
				t.Fatal(err)
			}
			if scenario == "success" {
				waitForStatus(t, c, func(s Status) bool { return s.Connected })
			}
			if err := c.Connect(ctx, "sk-test-key-in-memory"); err != nil {
				t.Fatal(err)
			}
			s := c.Status()
			if s.PendingLogin != nil || !s.Connected || s.AccountType != "apiKey" {
				t.Fatalf("API key status: %+v", s)
			}
			if _, err := os.Stat(filepath.Join(c.AuthDir, "auth.json")); !os.IsNotExist(err) {
				t.Fatalf("credentials left after switching: %v", err)
			}
		})
	}
}

func TestTurnAccountErrors(t *testing.T) {
	for scenario, want := range map[string]string{"unauthorized": "sign in again", "usage": "usage limit reached"} {
		t.Run(scenario, func(t *testing.T) {
			c := mockCodex(t, scenario)
			ctx := context.Background()
			if _, err := c.StartPersonalLogin(ctx); err != nil {
				t.Fatal(err)
			}
			waitForStatus(t, c, func(s Status) bool { return s.Connected })
			err := c.Turn(ctx, "Summarize host health", "", func(Event) error { return nil })
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("turn: %v, want %q", err, want)
			}
		})
	}
}

func TestPersonalRoutesRequireSessionAndCSRF(t *testing.T) {
	const origin = "https://panel.example.com"
	c := mockCodex(t, "pending")
	db, err := database.Open(filepath.Join(t.TempDir(), "oppsai.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	service := auth.New(db)
	if _, err := service.Setup(context.Background(), "owner", "fixture password"); err != nil {
		t.Fatal(err)
	}
	store := audit.Store{DB: db}
	handler := api.New(api.Options{Database: db, Auth: service, Origin: origin, Register: func(r chi.Router) {
		Handler{Provider: c, Audit: store}.Routes(r)
	}})
	var cookie *http.Cookie
	call := func(method, path, requestOrigin, csrf, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Origin", requestOrigin)
		r.Header.Set("X-CSRF-Token", csrf)
		r.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: got %d, want %d (%s)", method, path, w.Code, want, w.Body)
		}
		return w
	}
	const statusPath = "/api/ai/status"
	const startPath = "/api/ai/personal/start"
	const cancelPath = "/api/ai/personal/cancel"
	call("GET", statusPath, origin, "", "", 401)
	call("POST", startPath, origin, "", "", 401)
	call("POST", cancelPath, origin, "", "", 401)
	w := call("POST", "/api/login", origin, "", `{"username":"owner","password":"fixture password"}`, 200)
	session := decodeBody[auth.Session](t, w)
	cookie = w.Result().Cookies()[0]
	call("POST", startPath, origin, "", "", 403)
	call("POST", startPath, "https://other.example", session.CSRF, "", 403)
	call("POST", cancelPath, origin, "", "", 403)
	call("POST", "/ai/personal/start", origin, session.CSRF, "", 405)

	status := func() Status {
		return decodeBody[Status](t, call("GET", statusPath, origin, "", "", 200))
	}
	if s := status(); !s.Available || !s.PersonalAccountAvailable || s.Connected || s.PendingLogin != nil {
		t.Fatalf("initial status: %+v", s)
	}
	w = call("POST", startPath, origin, session.CSRF, "", 200)
	login := decodeBody[PendingLogin](t, w)
	if w.Header().Get("Cache-Control") != "no-store" || login.UserCode != "ABCD-1234" || strings.Contains(w.Body.String(), "login-id") {
		t.Fatalf("challenge response: %s", w.Body)
	}
	call("POST", cancelPath, origin, "incorrect", "", 403)
	if s := status(); s.PendingLogin == nil || *s.PendingLogin != login {
		t.Fatalf("pending status: %+v", s)
	}
	call("POST", cancelPath, origin, session.CSRF, "", 204)
	if s := status(); s.PendingLogin != nil || s.Connected {
		t.Fatalf("cancelled status: %+v", s)
	}
	auditEntries, err := store.List(context.Background())
	if err != nil || len(auditEntries) < 2 || auditEntries[0].Action != "ai.personal.cancel" || auditEntries[1].Action != "ai.personal.start" {
		t.Fatalf("audit entries: %+v, %v", auditEntries, err)
	}
	if auditEntries[0].Target != "" || auditEntries[1].Target != "" {
		t.Fatalf("unexpected audit targets: %+v", auditEntries[:2])
	}
}

func decodeBody[T any](t *testing.T, w *httptest.ResponseRecorder) T {
	t.Helper()
	var result T
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatalf("response: %v (%s)", err, w.Body)
	}
	return result
}

func TestCodexUsageRPC(t *testing.T) {
	c := mockCodex(t, "success")
	ctx := context.Background()
	if _, err := c.StartPersonalLogin(ctx); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, c, func(s Status) bool { return s.Connected })
	limits, err := c.usage(ctx)
	if err != nil || len(limits) != 2 || limits[0].ID != "codex" ||
		limits[0].Primary == nil || limits[0].Primary.UsedPercent == nil ||
		*limits[0].Primary.UsedPercent != 0 || limits[0].Secondary == nil || limits[1].Name != "Mini" {
		t.Fatalf("usage: %+v, %v", limits, err)
	}
	if err := c.Connect(ctx, "sk-test-key-in-memory"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.usage(ctx); err != errUsageAccount {
		t.Fatalf("API key usage: %v", err)
	}
}

func TestCodexModelsAndSelectedTurn(t *testing.T) {
	c := mockCodex(t, "success")
	ctx := context.Background()
	if err := c.Connect(ctx, "sk-test-key-in-memory"); err != nil {
		t.Fatal(err)
	}
	models, err := c.Models(ctx)
	if err != nil || len(models) != 2 || !models[0].IsDefault || models[0].Model != "gpt-5-codex" || models[1].Model != "o4-mini" {
		t.Fatalf("models: %+v, %v", models, err)
	}
	var events []Event
	if err := c.TurnWithOptions(ctx, TurnOptions{Prompt: "Check", Model: "o4-mini", Effort: "high"}, func(event Event) error {
		events = append(events, event)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(events) != 4 || events[2].Type != "usage" || events[2].Usage.TotalTokens != 175 {
		t.Fatalf("selected turn events: %+v", events)
	}
	if err := c.TurnWithOptions(ctx, TurnOptions{Prompt: "Check", Model: "bad model!"}, func(Event) error { return nil }); err == nil {
		t.Fatal("expected invalid model name to be rejected")
	}

	// Concurrent Models + usage RPCs must serialize cleanly without returning errBusy.
	if _, err := c.StartPersonalLogin(ctx); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, c, func(s Status) bool { return s.Connected })
	errs := make(chan error, 2)
	go func() { _, err := c.Models(ctx); errs <- err }()
	go func() { _, err := c.usage(ctx); errs <- err }()
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatalf("concurrent RPC failed: %v", err)
		}
	}
}

func TestRPCRejectionKeepsSession(t *testing.T) {
	for _, scenario := range []string{"reject-thread", "reject-turn"} {
		t.Run(scenario, func(t *testing.T) {
			c := mockCodex(t, scenario)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if _, err := c.StartPersonalLogin(ctx); err != nil {
				t.Fatal(err)
			}
			waitForStatus(t, c, func(s Status) bool { return s.Connected })
			emit := func(Event) error { return nil }
			if err := c.Turn(ctx, "first", "", emit); !errors.Is(err, errRejected) || !strings.Contains(err.Error(), "private provider details") || !c.Connected() {
				t.Fatalf("rejected turn: %v, connected=%v", err, c.Connected())
			}
			if err := c.Turn(ctx, "second", "", emit); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestProviderMessageRedactsCredentials(t *testing.T) {
	err := rpcRejection(json.RawMessage(`{"code":-32602,"message":"Unsupported model. Authorization: Bearer secret-token sk-secret123"}`))
	if !errors.Is(err, errRejected) || !strings.Contains(err.Error(), "Unsupported model") || strings.Contains(err.Error(), "secret-token") || strings.Contains(err.Error(), "sk-secret123") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestCodexAutoRecoversDeadProcessAndWorkDir(t *testing.T) {
	c := mockCodex(t, "success")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := c.StartPersonalLogin(ctx); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, c, func(s Status) bool { return s.Connected })

	// Simulate leftover cache in codex-work and a crashed App Server process.
	c.mu.Lock()
	p := c.process
	c.mu.Unlock()
	p.stopAndWait()
	if err := os.WriteFile(filepath.Join(c.Directory, "stale.tmp"), []byte("leftover"), 0600); err != nil {
		t.Fatal(err)
	}

	if models, err := c.Models(ctx); err != nil || len(models) == 0 {
		t.Fatalf("expected Models to auto-recover dead ChatGPT session: models=%+v err=%v", models, err)
	}
	p.stopAndWait()
	c.mu.Lock()
	c.process.stopAndWait()
	c.mu.Unlock()

	var final string
	if err := c.Turn(ctx, "Recover and respond", "", func(e Event) error {
		if e.Type == "delta" {
			final += e.Text
		}
		return nil
	}); err != nil || !strings.Contains(final, "Advisory response") {
		t.Fatalf("expected Turn to auto-recover dead ChatGPT session: final=%q err=%v", final, err)
	}
	if _, err := os.Stat(filepath.Join(c.Directory, "stale.tmp")); !os.IsNotExist(err) {
		t.Fatalf("expected stale workdir entry to be cleaned: %v", err)
	}
}
