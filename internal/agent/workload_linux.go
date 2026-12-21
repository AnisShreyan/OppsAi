//go:build linux

package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/AnisShreyan/OppsAi/internal/platform"
)

type workloadWorker struct {
	account   identity
	socket    string
	buildBus  string
	mutations chan struct{}
}

func newWorkloadWorker(cfg Config, dashboard, terminal identity) (*workloadWorker, error) {
	if cfg.DeployUser == "" && cfg.DeploySocket == "" && cfg.DeployBuildBus == "" {
		return nil, nil
	}
	account, err := getIdentity(cfg.DeployUser)
	if err != nil {
		return nil, err
	}
	if account.uid == dashboard.uid || account.uid == terminal.uid ||
		account.gid == dashboard.gid || account.gid == terminal.gid || account.gid == terminal.group {
		return nil, errors.New("workloads require a distinct Linux user and primary group")
	}
	if !filepath.IsAbs(account.home) || filepath.Clean(account.home) != account.home || account.home == "/" ||
		!filepath.IsAbs(cfg.DeploySocket) || filepath.Clean(cfg.DeploySocket) != cfg.DeploySocket {
		return nil, errors.New("workloads require a private home and a clean absolute Podman socket path")
	}
	buildBus := cfg.DeployBuildBus
	if buildBus == "" {
		buildBus = filepath.Join("/run/user", strconv.FormatUint(uint64(account.uid), 10), "bus")
	}
	if !filepath.IsAbs(buildBus) || filepath.Clean(buildBus) != buildBus {
		return nil, errors.New("workloads require a clean absolute build bus path")
	}
	account.group = terminal.group
	return &workloadWorker{account: account, socket: cfg.DeploySocket, buildBus: buildBus, mutations: make(chan struct{}, 2)}, nil
}

func (s server) serveWorkload(parent context.Context, conn *net.UnixConn, req platform.WorkloadRequest) {
	if s.workloads == nil {
		_ = writeMessage(conn, response{Error: "unavailable"})
		return
	}
	timeout := 30 * time.Second
	switch req.Action {
	case "status", "endpoint", "logs", "capabilities", "inventory", "worker-repair-check":
	default:
		select {
		case s.workloads.mutations <- struct{}{}:
			defer func() { <-s.workloads.mutations }()
		default:
			reply := WorkloadOutput(platform.WorkloadResult{}, platform.ErrWorkloadBusy)
			_ = writeMessage(conn, response{Workload: &reply})
			return
		}
		if req.Action == "deploy" {
			timeout = 5 * time.Minute
		}
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	_ = conn.SetReadDeadline(time.Time{})
	_ = conn.SetWriteDeadline(time.Now().Add(timeout + 2*time.Second))
	// Every request is one frame. Further input or a disconnect cancels the work.
	go func() {
		var extra [1]byte
		_, _ = conn.Read(extra[:])
		cancel()
	}()
	reply := s.workloads.run(ctx, s.workspace.Name(), req)
	_ = writeMessage(conn, response{Workload: &reply})
}

func (w *workloadWorker) run(ctx context.Context, workspace string, req platform.WorkloadRequest) WorkloadReply {
	body, err := json.Marshal(req)
	if err != nil {
		return WorkloadOutput(platform.WorkloadResult{}, err)
	}
	binary, err := os.Executable()
	if err != nil {
		return WorkloadOutput(platform.WorkloadResult{}, err)
	}
	cmd := exec.CommandContext(ctx, binary, "--workload-worker", workspace, w.account.home, w.socket, w.buildBus)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LANG=C.UTF-8", "HOME=" + w.account.home}
	cmd.Dir = "/"
	cmd.Stdin = bytes.NewReader(body)
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{
		Uid: w.account.uid, Gid: w.account.gid, Groups: []uint32{w.account.group},
	}}
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 16 * time.Second
	var output cappedBuffer
	cmd.Stdout = &output
	if err := cmd.Run(); err != nil || output.truncated {
		return WorkloadOutput(platform.WorkloadResult{}, ErrOperation)
	}
	var reply WorkloadReply
	if err := decodeMessage(output.body.Bytes(), &reply); err != nil {
		return WorkloadOutput(platform.WorkloadResult{}, err)
	}
	return reply
}
