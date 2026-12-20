//go:build linux

package agent

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"
)

const maxConnections = 32

type identity struct {
	uid   uint32
	gid   uint32
	group uint32
	name  string
	home  string
}

type server struct {
	dashboard identity
	terminal  identity
	workspace *os.File
	systemd   systemd
	terminals chan struct{}
	workloads *workloadWorker
	proxy     *caddyProxy
}

func peerUID(conn *net.UnixConn) (uint32, error) {
	raw, err := conn.SyscallConn()
	if err != nil {
		return 0, err
	}
	var credentials *unix.Ucred
	var socketErr error
	if err := raw.Control(func(fd uintptr) {
		credentials, socketErr = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
	}); err != nil {
		return 0, err
	}
	if socketErr != nil {
		return 0, socketErr
	}
	return credentials.Uid, nil
}

func verifyServer(conn net.Conn) error {
	peer, err := peerUID(conn.(*net.UnixConn))
	if err != nil || peer != 0 {
		return errors.New("agent peer is not root")
	}
	return nil
}

func getIdentity(name string) (identity, error) {
	account, err := user.Lookup(name)
	if err != nil {
		return identity{}, err
	}
	uid, uidErr := strconv.ParseUint(account.Uid, 10, 32)
	gid, gidErr := strconv.ParseUint(account.Gid, 10, 32)
	if uidErr != nil || gidErr != nil || uid == 0 || gid == 0 {
		return identity{}, errors.New("agent accounts must use non-root UIDs and GIDs")
	}
	return identity{uid: uint32(uid), gid: uint32(gid), name: account.Username, home: account.HomeDir}, nil
}

func criticalUnit(name string) bool {
	prefixes := []string{"oppsai", "systemd-", "init", "dbus", "ssh", "network", "networking", "getty", "serial-getty", "user@", "nftables", "ufw", "apparmor", "auditd", "polkit"}
	name = strings.ToLower(name)
	for _, prefix := range prefixes {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

func loadUnits(path string) (map[string]bool, error) {
	result := make(map[string]bool)
	if path == "" {
		return result, nil
	}
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if errors.Is(err, unix.ENOENT) {
		return result, nil
	}
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(fd), path)
	defer file.Close()
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil || stat.Uid != 0 || stat.Mode&unix.S_IFMT != unix.S_IFREG || stat.Mode&0022 != 0 || stat.Size > 32768 {
		return nil, errors.New("managed units file must be a small root-owned regular file with no group or other writes")
	}
	scanner := bufio.NewScanner(io.LimitReader(file, 32768))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if !unitName.MatchString(line) || criticalUnit(line) {
			return nil, fmt.Errorf("unsafe managed unit %q", line)
		}
		result[line] = true
	}
	return result, scanner.Err()
}

func listen(path string, gid uint32) (*net.UnixListener, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil, errors.New("agent socket must use a clean absolute path")
	}
	dir := filepath.Dir(path)
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil || resolved != dir {
		return nil, errors.New("agent socket directory must exist without symbolic links")
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() || info.Sys().(*syscall.Stat_t).Uid != 0 || info.Mode().Perm()&0022 != 0 {
		return nil, errors.New("agent socket directory must be root-owned and protected from unprivileged writes")
	}
	// Interrupted or forced service stops can leave an orphaned socket inode.
	if existing, statErr := os.Lstat(path); statErr == nil {
		if existing.Mode()&os.ModeSocket == 0 || existing.Sys().(*syscall.Stat_t).Uid != 0 {
			return nil, errors.New("agent socket path is occupied")
		}
		conn, dialErr := net.DialTimeout("unix", path, time.Second)
		if conn != nil {
			_ = conn.Close()
		}
		if !errors.Is(dialErr, syscall.ECONNREFUSED) {
			return nil, errors.New("agent socket is already in use")
		}
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return nil, statErr
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, err
	}
	if err := os.Chown(path, 0, int(gid)); err != nil {
		_ = listener.Close()
		return nil, err
	}
	if err := os.Chmod(path, 0660); err != nil {
		_ = listener.Close()
		return nil, err
	}
	return listener, nil
}

func Serve(ctx context.Context, cfg Config) error {
	if os.Geteuid() != 0 {
		return errors.New("the Linux management agent requires root")
	}
	dashboard, err := getIdentity(cfg.DashboardUser)
	if err != nil {
		return fmt.Errorf("dashboard account: %w", err)
	}
	terminal, err := getIdentity(cfg.TerminalUser)
	if err != nil {
		return fmt.Errorf("terminal account: %w", err)
	}
	if terminal.uid == dashboard.uid || terminal.gid == dashboard.gid {
		return errors.New("terminal and dashboard accounts must have separate UIDs and primary GIDs")
	}
	group, err := user.LookupGroup(cfg.TerminalGroup)
	if err != nil {
		return fmt.Errorf("terminal project group: %w", err)
	}
	gid, err := strconv.ParseUint(group.Gid, 10, 32)
	if err != nil || gid == 0 || uint32(gid) == dashboard.gid {
		return errors.New("use a separate non-root project group")
	}
	terminal.group = uint32(gid)
	if !filepath.IsAbs(terminal.home) || terminal.home == "/" {
		return errors.New("terminal account requires a private home directory")
	}
	root := cfg.ProjectRoot
	if !filepath.IsAbs(root) || filepath.Clean(root) != root || root == "/" {
		return errors.New("project root must exist without symbolic links")
	}
	rootFD, err := unix.Openat2(unix.AT_FDCWD, root, &unix.OpenHow{
		Flags: unix.O_PATH | unix.O_DIRECTORY | unix.O_CLOEXEC, Resolve: unix.RESOLVE_NO_SYMLINKS,
	})
	if err != nil {
		return fmt.Errorf("open agent project root: %w", err)
	}
	workspace := os.NewFile(uintptr(rootFD), root)
	defer workspace.Close()
	info, err := workspace.Stat()
	if err != nil || !info.IsDir() || info.Sys().(*syscall.Stat_t).Uid != 0 {
		return errors.New("project root must be a root-owned directory")
	}
	units, err := loadUnits(cfg.Units)
	if err != nil {
		return fmt.Errorf("managed units policy: %w", err)
	}
	workloads, err := newWorkloadWorker(cfg, dashboard, terminal)
	if err != nil {
		return err
	}
	proxy, err := newCaddyProxy(cfg)
	if err != nil {
		return err
	}
	listener, err := listen(cfg.Socket, dashboard.gid)
	if err != nil {
		return err
	}
	defer listener.Close()
	ctx, cancel := context.WithCancel(ctx)
	cancelListener := context.AfterFunc(ctx, func() { _ = listener.Close() })
	defer cancelListener()
	var handlers sync.WaitGroup
	defer func() {
		cancel()
		handlers.Wait()
	}()
	srv := server{dashboard: dashboard, terminal: terminal, workspace: workspace, systemd: systemd{units}, terminals: make(chan struct{}, 8), workloads: workloads, proxy: proxy}
	connections := make(chan struct{}, maxConnections)
	slog.Info("Linux management agent is listening", "socket", cfg.Socket)
	for {
		conn, err := listener.AcceptUnix()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		select {
		case connections <- struct{}{}:
			handlers.Go(func() {
				defer func() { <-connections }()
				defer conn.Close()
				stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
				defer stop()
				srv.handle(ctx, conn)
			})
		default:
			_ = conn.Close()
		}
	}
}

func (s server) handle(ctx context.Context, conn *net.UnixConn) {
	uid, err := peerUID(conn)
	if err != nil || uid != s.dashboard.uid {
		return
	}
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	var req request
	if readMessage(conn, &req, 128*1024) != nil || !validRequest(req) {
		_ = writeMessage(conn, response{Error: "forbidden"})
		return
	}
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
	var result response
	switch req.Op {
	case "domain":
		result = s.proxy.serve(ctx, *req.Domain)
		_ = writeMessage(conn, result)
		return
	case "workload":
		s.serveWorkload(ctx, conn, *req.Workload)
		return
	case "services":
		result.Services, err = s.discover(ctx)
	case "inventory":
		result.Inventory, err = s.inventory(ctx)
	case "change":
		err = s.systemd.Change(ctx, req.Unit, req.Action)
	case "inspect-service":
		state, inspectErr := s.systemd.Inspect(ctx, req.Unit)
		result.Service, err = &state, inspectErr
	case "restart-failed-service":
		err = s.systemd.RestartFailed(ctx, req.Unit)
	case "logs":
		result.Logs, err = s.systemd.Logs(ctx, req.Unit)
	case "terminal":
		s.serveTerminal(ctx, conn, req.Path)
		return
	}
	if errors.Is(err, ErrForbidden) {
		result.Error = "forbidden"
	} else if err != nil {
		result.Error = "operation"
	}
	_ = writeMessage(conn, result)
}

func validRequest(req request) bool {
	if req.Op == "domain" {
		return req.Unit == "" && req.Action == "" && req.Path == "" && req.Workload == nil && req.Domain != nil && req.Domain.Valid()
	}
	if req.Domain != nil {
		return false
	}
	if req.Op == "workload" {
		return req.Unit == "" && req.Action == "" && req.Path == "" && req.Workload != nil && req.Workload.Valid()
	}
	if req.Workload != nil {
		return false
	}
	switch req.Op {
	case "services", "inventory":
		return req.Unit == "" && req.Action == "" && req.Path == ""
	case "change":
		return unitName.MatchString(req.Unit) && validServiceAction(req.Action) && req.Path == ""
	case "logs", "inspect-service", "restart-failed-service":
		return unitName.MatchString(req.Unit) && req.Action == "" && req.Path == ""
	case "terminal":
		return req.Unit == "" && req.Action == "" && ValidTerminalPath(req.Path)
	default:
		return false
	}
}

func (s server) serveTerminal(parent context.Context, conn *net.UnixConn, path string) {
	select {
	case s.terminals <- struct{}{}:
		defer func() { <-s.terminals }()
	default:
		_ = writeMessage(conn, response{Error: "unavailable"})
		return
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Hour)
	defer cancel()
	fd, err := unix.Openat2(int(s.workspace.Fd()), path, &unix.OpenHow{
		Flags:   unix.O_PATH | unix.O_DIRECTORY | unix.O_CLOEXEC,
		Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_XDEV,
	})
	if err != nil {
		_ = writeMessage(conn, response{Error: "forbidden"})
		return
	}
	project := os.NewFile(uintptr(fd), path)
	// After the credential drop, require normal path permissions and verify
	// that the working directory matches the confined directory descriptor.
	const enterProject = `cd -P -- "$1" && [[ . -ef /proc/self/fd/3 ]] || exit 1
exec 3<&-
umask 0002
exec /bin/bash --noprofile --norc -i`
	cmd := exec.Command("/bin/bash", "--noprofile", "--norc", "-c", enterProject, "oppsai-shell", "./"+path)
	cmd.Dir = s.workspace.Name()
	cmd.ExtraFiles = []*os.File{project}
	cmd.Env = []string{"PATH=/usr/local/bin:/usr/bin:/bin", "HOME=" + s.terminal.home, "USER=" + s.terminal.name, "LOGNAME=" + s.terminal.name, "TERM=xterm-256color", "LANG=C.UTF-8"}
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{
		Uid: s.terminal.uid, Gid: s.terminal.gid, Groups: []uint32{s.terminal.group},
	}}
	master, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 24, Cols: 80})
	_ = project.Close()
	if err != nil {
		_ = writeMessage(conn, response{Error: "operation"})
		return
	}

	master, err = pollableTerminal(master)
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		_ = writeMessage(conn, response{Error: "operation"})
		return
	}
	finished := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(finished)
		// Give the output loop time to forward data buffered when the shell exits.
		timer := time.NewTimer(500 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-ctx.Done():
		case <-timer.C:
			cancel()
		}
	}()
	interrupt := context.AfterFunc(ctx, func() {
		_ = conn.Close()
		_ = master.Close()
	})
	defer interrupt()
	defer func() {
		// Bash relays SIGHUP to its jobs. Give it time to do so before
		// forcing a shell that ignores hangup to exit.
		_ = cmd.Process.Signal(syscall.SIGHUP)
		_ = master.Close()
		timer := time.NewTimer(500 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-finished:
		case <-timer.C:
			_ = cmd.Process.Kill()
			<-finished
		}
	}()

	if err := writeMessage(conn, response{}); err != nil {
		return
	}
	_ = conn.SetDeadline(time.Time{})
	inputDone := make(chan struct{})
	go func() {
		defer close(inputDone)
		defer cancel()
		for {
			kind, data, err := ReadFrame(conn)
			if err != nil {
				return
			}
			switch kind {
			case FrameInput:
				if _, err := master.Write(data); err != nil {
					return
				}
			case FrameResize:
				if len(data) != 4 {
					return
				}
				rows, cols := binary.BigEndian.Uint16(data), binary.BigEndian.Uint16(data[2:])
				if rows < 1 || rows > 1000 || cols < 1 || cols > 1000 {
					return
				}
				_ = resizeTerminal(master, rows, cols)
			default:
				return
			}
		}
	}()
	output := make([]byte, 16*1024)
	for {
		n, err := master.Read(output)
		if n != 0 {
			_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if WriteFrame(conn, FrameOutput, output[:n]) != nil {
				break
			}
		}
		if err != nil {
			break
		}
	}
	cancel()
	<-inputDone
}

// pollableTerminal makes reads and writes interruptible when the browser goes
// away, including when a program leaves the terminal in a blocked state.
func pollableTerminal(master *os.File) (*os.File, error) {
	defer master.Close()
	fd, err := unix.FcntlInt(master.Fd(), unix.F_DUPFD_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	if err := unix.SetNonblock(fd, true); err != nil {
		_ = unix.Close(fd)
		return nil, err
	}
	return os.NewFile(uintptr(fd), master.Name()), nil
}

func resizeTerminal(master *os.File, rows, cols uint16) error {
	raw, err := master.SyscallConn()
	if err != nil {
		return err
	}
	var resizeErr error
	if err := raw.Control(func(fd uintptr) {
		resizeErr = unix.IoctlSetWinsize(int(fd), unix.TIOCSWINSZ, &unix.Winsize{Row: rows, Col: cols})
	}); err != nil {
		return err
	}
	return resizeErr
}
