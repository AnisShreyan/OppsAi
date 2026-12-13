package ai

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"
)

var errProvider = errors.New("Codex App Server disconnected or rejected the request")

type message struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  json.RawMessage `json:"error"`
}

type process struct {
	cmd       *exec.Cmd
	in        io.WriteCloser
	enc       *json.Encoder
	inbox     chan message
	done      chan struct{}
	closed    chan struct{}
	closeOnce sync.Once
	nextID    int
}

func launch(binary, dir string) (*process, error) {
	cmd := exec.Command(binary, "app-server", "--listen", "stdio://", "--strict-config",
		"-c", `cli_auth_credentials_store="ephemeral"`,
		"-c", `sandbox_mode="read-only"`,
		"-c", `approval_policy="never"`,
		"-c", `web_search="disabled"`,
		"-c", `mcp_servers={}`,
		"-c", `features.shell_tool=false`,
		"-c", `features.unified_exec=false`,
		"-c", `features.plugins=false`,
		"-c", `features.apps=false`,
		"-c", `features.skill_mcp_dependency_install=false`,
	)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LANG=C.UTF-8", "RUST_LOG=off"}
	cmd.Stderr = io.Discard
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
	p := &process{cmd: cmd, in: input, enc: json.NewEncoder(input), inbox: make(chan message, 64), done: make(chan struct{}), closed: make(chan struct{})}
	go func() {
		defer close(p.done)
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
			}
		}
		_ = p.cmd.Process.Kill()
		_ = p.cmd.Wait()
	}()
	return p, nil
}

func (p *process) stop() {
	p.closeOnce.Do(func() {
		close(p.closed)
		_ = p.cmd.Process.Kill()
		_ = p.in.Close()
	})
}

func (p *process) send(ctx context.Context, value any) error {
	finished := make(chan error, 1)
	go func() { finished <- p.enc.Encode(value) }()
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
			if len(m.Error) > 0 || out != nil && json.Unmarshal(m.Result, out) != nil {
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

func safeWorkDir(path string) error {
	if err := os.Mkdir(path, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm() != 0700 {
		return errors.New("Codex working directory must have mode 0700")
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return err
	}
	if len(entries) != 0 {
		return errors.New("Codex working directory must be empty")
	}
	return nil
}
