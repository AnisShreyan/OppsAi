package ai

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
)

var errProvider = errors.New("Codex App Server disconnected or rejected the request")

// A matched RPC error ends only that request. Never expose provider payloads.
var errRejected = errors.New("Codex rejected the request. Check the selected model, reasoning effort and account limits.")

// Provider text is only shown to an authenticated operator. Strip common
// credential formats, control characters, and bound its size before display.
var credentialPattern = regexp.MustCompile(`(?i)(bearer[[:space:]]+[^[:space:]]+|sk-[a-z0-9_-]+|eyJ[a-z0-9_-]+\.[a-z0-9_-]+\.[a-z0-9_-]+|(?:api[_-]?key|access[_-]?token|refresh[_-]?token|authorization|password)["']?[[:space:]]*[:=][[:space:]]*["']?(?:bearer[[:space:]]+)?[^[:space:],;"'}]+)`)

func providerMessage(message string) string {
	message = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, message)
	message = credentialPattern.ReplaceAllString(message, "[redacted]")
	message = strings.TrimSpace(message)
	chars := []rune(message)
	if len(chars) > 500 {
		message = string(chars[:500]) + "…"
	}
	return message
}

func rpcRejection(raw json.RawMessage) error {
	var reply struct {
		Code    int
		Message string
	}
	if json.Unmarshal(raw, &reply) != nil {
		return errRejected
	}
	if message := providerMessage(reply.Message); message != "" {
		return fmt.Errorf("%w (RPC %d): %s", errRejected, reply.Code, message)
	}
	return errRejected
}

const diagnosticPermissions = "oppsai_diagnostics"

type message struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  json.RawMessage `json:"error"`
}

type stderrBuffer struct {
	mu  sync.Mutex
	buf []byte
}

func (b *stderrBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	const limit = 4096
	if len(p) >= limit {
		b.buf = append(b.buf[:0], p[len(p)-limit:]...)
	} else {
		drop := max(0, len(b.buf)+len(p)-limit)
		b.buf = append(b.buf[:copy(b.buf, b.buf[drop:])], p...)
	}
	return len(p), nil
}

func (b *stderrBuffer) text() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return providerMessage(string(b.buf))
}

type process struct {
	cmd       *exec.Cmd
	in        io.WriteCloser
	out       io.ReadCloser
	enc       *json.Encoder
	stderr    *stderrBuffer
	inbox     chan message
	done      chan struct{}
	closed    chan struct{}
	closeOnce sync.Once
	writeMu   sync.Mutex
	nextID    int
}

func launch(binary, dir, authDir, store string) (*process, error) {
	if store != "file" && store != "ephemeral" {
		return nil, errProvider
	}
	var removeProfile func()
	if authDir == "" {
		home, err := os.MkdirTemp(filepath.Dir(dir), "codex-profile-")
		if err != nil {
			return nil, err
		}
		authDir = home
		removeProfile = func() { _ = os.RemoveAll(home) }
	}
	started := false
	defer func() {
		if !started && removeProfile != nil {
			removeProfile()
		}
	}()
	cmd := exec.Command(binary, "app-server", "--listen", "stdio://", "--strict-config",
		"-c", `cli_auth_credentials_store="`+store+`"`,
		"-c", `default_permissions="`+diagnosticPermissions+`"`,
		"-c", `permissions.`+diagnosticPermissions+`.filesystem={":workspace_roots"={"."="read"}}`,
		"-c", `permissions.`+diagnosticPermissions+`.network.enabled=false`,
		"-c", `approval_policy="never"`,
		"-c", `web_search="disabled"`,
		"-c", `mcp_servers={}`,
		"-c", `features.shell_tool=false`,
		"-c", `features.unified_exec=false`,
		"-c", `features.plugins=false`,
		"-c", `features.apps=false`,
		"-c", `features.code_mode=false`,
		"-c", `features.code_mode_host=false`,
		"-c", `features.multi_agent=false`,
		"-c", `features.multi_agent_v2=false`,
		"-c", `features.computer_use=false`,
		"-c", `features.image_generation=false`,
		"-c", `features.shell_snapshot=false`,
		"-c", `features.skip_host_skill_discovery=true`,
		"-c", `features.skill_mcp_dependency_install=false`,
	)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=/usr/local/bin:/usr/bin:/bin", "LANG=C.UTF-8", "RUST_LOG=off"}
	for _, key := range []string{"SSL_CERT_FILE", "SSL_CERT_DIR", "HTTPS_PROXY", "HTTP_PROXY", "NO_PROXY"} {
		if val := os.Getenv(key); val != "" {
			cmd.Env = append(cmd.Env, key+"="+val)
		}
	}
	if authDir != "" {
		cmd.Env = append(cmd.Env, "HOME="+authDir, "CODEX_HOME="+authDir)
	}
	stderr := &stderrBuffer{}
	cmd.Stderr = stderr
	cmd.WaitDelay = 3 * time.Second
	input, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		input.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		input.Close()
		output.Close()
		return nil, err
	}
	started = true
	p := &process{cmd: cmd, in: input, out: output, enc: json.NewEncoder(input), stderr: stderr, inbox: make(chan message, 64), done: make(chan struct{}), closed: make(chan struct{})}
	go func() {
		defer close(p.done)
		if removeProfile != nil {
			defer removeProfile()
		}
		defer close(p.inbox)
		scanner := bufio.NewScanner(output)
		scanner.Buffer(make([]byte, 16<<10), 2<<20)
		for scanner.Scan() {
			var m message
			if err := json.Unmarshal(scanner.Bytes(), &m); err != nil {
				break
			}
			select {
			case p.inbox <- m:
			case <-p.closed:
				_ = p.cmd.Wait()
				return
			default:
				// Stop on sustained backpressure while the client is idle or stalled.
				timer := time.NewTimer(15 * time.Second)
				select {
				case p.inbox <- m:
					timer.Stop()
					continue
				case <-p.closed:
				case <-timer.C:
				}
				timer.Stop()
				p.stop()
				_ = p.cmd.Wait()
				return
			}
		}
		p.stop()
		_ = p.cmd.Wait()
		if tail := p.stderr.text(); tail != "" {
			slog.Warn("Codex App Server exited with stderr output", "stderr", tail)
		}
	}()
	return p, nil
}

func (p *process) stop() {
	p.closeOnce.Do(func() {
		close(p.closed)
		_ = p.cmd.Process.Kill()
		_ = p.in.Close()
		_ = p.out.Close()
	})
}

func (p *process) stopAndWait() {
	p.stop()
	<-p.done
}

func (p *process) send(ctx context.Context, value any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	finished := make(chan error, 1)
	go func() {
		p.writeMu.Lock()
		defer p.writeMu.Unlock()
		finished <- p.enc.Encode(value)
	}()
	select {
	case <-ctx.Done():
		p.stop()
		return ctx.Err()
	case err := <-finished:
		if err != nil {
			p.stop()
			return errProvider
		}
		return nil
	}
}

func (p *process) request(ctx context.Context, method string, params any) (int, error) {
	p.nextID++
	return p.nextID, p.send(ctx, map[string]any{"id": p.nextID, "method": method, "params": params})
}

func (p *process) call(ctx context.Context, method string, params any, out any) error {
	id, err := p.request(ctx, method, params)
	if err != nil {
		return err
	}
	for {
		m, err := p.read(ctx)
		if err != nil {
			return err
		}
		if m.Method == "" && responseID(m) == id {
			if len(m.Error) > 0 {
				return rpcRejection(m.Error)
			}
			if out != nil && json.Unmarshal(m.Result, out) != nil {
				return errProvider
			}
			return nil
		}
		if m.Method != "" && len(m.ID) > 0 {
			if err := p.deny(ctx, m); err != nil {
				return err
			}
		}
	}
}

func (p *process) read(ctx context.Context) (message, error) {
	select {
	case <-ctx.Done():
		return message{}, ctx.Err()
	case m, ok := <-p.inbox:
		if !ok {
			return message{}, errProvider
		}
		return m, nil
	}
}

func (p *process) deny(ctx context.Context, m message) error {
	response := map[string]any{"id": m.ID}
	switch m.Method {
	case "item/commandExecution/requestApproval", "item/fileChange/requestApproval":
		response["result"] = map[string]string{"decision": "decline"}
	case "item/permissions/requestApproval":
		response["result"] = map[string]any{"permissions": map[string]any{}, "scope": "turn"}
	case "mcpServer/elicitation/request":
		response["result"] = map[string]any{"action": "decline", "content": nil}
	default:
		response["error"] = map[string]any{"code": -32601, "message": "Client request is not supported"}
	}
	return p.send(ctx, response)
}

func responseID(m message) int {
	var id int
	_ = json.Unmarshal(m.ID, &id)
	return id
}

func initialize(ctx context.Context, p *process) error {
	if err := p.call(ctx, "initialize", map[string]any{
		"clientInfo":   map[string]string{"name": "oppsai", "title": "OppsAi", "version": "0.1.0"},
		"capabilities": map[string]bool{"experimentalApi": true},
	}, nil); err != nil {
		return err
	}
	return p.send(ctx, map[string]string{"method": "initialized"})
}

func ensurePrivateDir(path string) error {
	if err := os.Mkdir(path, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode() != os.ModeDir|0700 {
		return errors.New("Codex directory must be a non-symlink directory with mode 0700")
	}
	return nil
}

func safeWorkDir(path string) error {
	if err := ensurePrivateDir(path); err != nil {
		return err
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return err
	}
	var cleanupErr error
	for _, entry := range entries {
		cleanupErr = errors.Join(cleanupErr, os.RemoveAll(filepath.Join(path, entry.Name())))
	}
	return cleanupErr
}

func clearAuthDir(path string) error {
	if path == "" {
		return nil
	}
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err := ensurePrivateDir(path); err != nil {
		return err
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return err
	}
	var cleanupErr error
	for _, entry := range entries {
		cleanupErr = errors.Join(cleanupErr, os.RemoveAll(filepath.Join(path, entry.Name())))
	}
	return cleanupErr
}
