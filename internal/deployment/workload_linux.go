//go:build linux

package deployment

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/AnisShreyan/OppsAi/internal/platform"
)

var builtinRecipes = map[string]string{
	"node": `FROM docker.io/library/node:24-bookworm-slim
WORKDIR /app
COPY . .
RUN if [ -f package-lock.json ]; then npm ci --omit=dev; elif [ -f package.json ]; then npm install --omit=dev; fi && chmod -R a+rX /app
ENV HOME=/tmp
CMD ["sh", "-c", "if node -e 'const p=require(\"./package.json\"); process.exit(p.scripts&&p.scripts.start?0:1)' 2>/dev/null; then exec npm start; fi; for f in server.js index.js app.js main.js; do if [ -f \"$f\" ]; then exec node \"$f\"; fi; done; echo 'No start script or JS entrypoint found' >&2; exit 1"]
`,
	"go": `FROM docker.io/library/golang:1.27 AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /app .
FROM docker.io/library/debian:trixie-slim
COPY --from=build /app /app
ENTRYPOINT ["/app"]
`,
	"python": `FROM docker.io/library/python:3.13-slim
WORKDIR /app
COPY . .
RUN if [ -f requirements.txt ]; then pip install --no-cache-dir -r requirements.txt; elif [ -f pyproject.toml ]; then pip install --no-cache-dir .; fi && chmod -R a+rX /app
ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1 HOME=/tmp
CMD ["sh", "-c", "for f in app.py main.py server.py; do if [ -f \"$f\" ]; then if command -v uvicorn >/dev/null 2>&1 && grep -qE '(FastAPI|ASGI|Starlette)' \"$f\" 2>/dev/null && ! grep -q '__main__' \"$f\" 2>/dev/null; then exec uvicorn \"${f%.py}:app\" --host 0.0.0.0 --port \"${PORT:-8080}\"; fi; exec python3 \"$f\"; fi; done; echo 'No app.py, main.py, or server.py found' >&2; exit 1"]
`,
	"rust": `FROM docker.io/library/rust:1.83-slim AS build
WORKDIR /src
COPY . .
RUN cargo build --release && bin=$(find target/release -maxdepth 1 -type f -executable | head -n 1) && cp "$bin" /app
FROM docker.io/library/debian:trixie-slim
COPY --from=build /app /app
ENTRYPOINT ["/app"]
`,
	"php": `FROM docker.io/library/php:8.3-cli
WORKDIR /app
COPY . .
RUN chmod -R a+rX /app
ENV HOME=/tmp
CMD ["sh", "-c", "exec php -S 0.0.0.0:${PORT:-8080}"]
`,
}

type workloadEngine struct {
	workspace, root, socket, buildBus string
}

type workloadRelease struct {
	ID       string                  `json:"id"`
	Config   platform.WorkloadConfig `json:"configuration"`
	Services []string                `json:"services,omitempty"`
}

type workloadState struct {
	Active          *workloadRelease `json:"active"`
	Previous        *workloadRelease `json:"previous"`
	Staging         string           `json:"staging,omitempty"`
	StagingServices int              `json:"stagingServices,omitempty"`
}

type logTail []byte

func (t *logTail) Write(p []byte) (int, error) {
	const limit = platform.MaxWorkloadLogs
	if len(p) >= limit {
		*t = append((*t)[:0], p[len(p)-limit:]...)
	} else {
		drop := max(0, len(*t)+len(p)-limit)
		*t = append((*t)[:copy(*t, (*t)[drop:])], p...)
	}
	return len(p), nil
}

func ownedWorkloadSocket(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode()&os.ModeSocket != 0 && info.Sys().(*syscall.Stat_t).Uid == uint32(os.Geteuid())
}

func (e workloadEngine) available(ctx context.Context) bool {
	// Reject a rootful daemon even if an operator points at the wrong socket.
	if !ownedWorkloadSocket(e.socket) || !ownedWorkloadSocket(e.buildBus) {
		return false
	}
	probe, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	result, err := e.podman(probe, "info", "--format", "{{.Host.Security.Rootless}}")
	return err == nil && strings.TrimSpace(result) == "true"
}

func (e workloadEngine) podman(ctx context.Context, args ...string) (string, error) {
	args = append([]string{"--remote", "--url", "unix://" + e.socket}, args...)
	return e.command(ctx, "/usr/bin/podman", args...)
}

func (e workloadEngine) command(ctx context.Context, binary string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + e.root, "LANG=C.UTF-8",
		"DBUS_SESSION_BUS_ADDRESS=unix:path=" + e.buildBus}
	cmd.WaitDelay = time.Second
	var out logTail
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	return string(out), err
}

func buildUnit(id string) string { return "oppsai-build-" + strings.ToLower(id) + ".service" }

func (e workloadEngine) build(ctx context.Context, id, recipe, staging string) (string, error) {
	// Keep the builder and OCI payload in sibling cgroups. OCI cleanup can kill
	// every process in the payload cgroup, while systemd can still stop both.
	const runBuild = `IFS= read -r group </proc/self/cgroup || exit 1
case "$group" in 0::/*/builder) ;; *) exit 1;; esac
group=${group#0::}
exec /usr/bin/podman --cgroup-manager=cgroupfs build --cgroup-parent "${group%/builder}/payload" "$@"`
	output, err := e.command(ctx, "/usr/bin/systemd-run", "--user", "--quiet", "--wait", "--pipe", "--collect",
		"--expand-environment=no", "--unit="+buildUnit(id), "--property=Delegate=yes", "--property=DelegateSubgroup=builder",
		"--property=KillMode=control-group",
		"--property=MemoryMax=1G", "--property=TasksMax=256", "--property=CPUQuota=100%",
		"--property=RuntimeMaxSec=4min30s", "--property=TimeoutStopSec=3s", "--",
		"/bin/sh", "-c", runBuild, "oppsai-build", "--layers=false", "--force-rm",
		"--tag", imageName(id), "--file", recipe, staging)
	if ctx.Err() != nil {
		e.stopBuild(ctx, id)
	}
	return output, err
}

func (e workloadEngine) stopBuild(ctx context.Context, id string) {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 6*time.Second)
	defer cancel()
	_, _ = e.command(cleanup, "/usr/bin/systemctl", "--user", "stop", buildUnit(id))
}

// RunWorkload runs only inside the unprivileged agent child.
func RunWorkload(ctx context.Context, workspace, root, socket, buildBus string, request platform.WorkloadRequest) (platform.WorkloadResult, error) {
	if os.Geteuid() == 0 || !request.Valid() {
		return platform.WorkloadResult{}, platform.ErrWorkloadInvalid
	}
	engine := workloadEngine{workspace: workspace, root: root, socket: socket, buildBus: buildBus}
	if request.Action == "worker-repair-check" || request.Action == "worker-repair" {
		if root != "/var/lib/oppsai-deploy" || socket != "/run/oppsai-deploy-engine/podman.sock" ||
			buildBus != "/run/oppsai-agent/build-bus" || !ownedWorkloadSocket(buildBus) {
			return platform.WorkloadResult{}, platform.ErrWorkloadInvalid
		}
		if info, err := os.Lstat(root); err != nil || !info.IsDir() || !privateDirectory(info) {
			return platform.WorkloadResult{}, platform.ErrWorkloadInvalid
		}
		healthy := engine.available(ctx)
		if request.Action == "worker-repair-check" || healthy {
			return platform.WorkloadResult{Verified: healthy}, nil
		}
		if _, err := engine.command(ctx, "/usr/bin/systemctl", "--user", "restart", "oppsai-podman.service"); err != nil {
			return platform.WorkloadResult{}, err
		}
		for attempt := 0; attempt < 4 && ctx.Err() == nil; attempt++ {
			if engine.available(ctx) {
				return platform.WorkloadResult{Verified: true}, nil
			}
			select {
			case <-ctx.Done():
			case <-time.After(time.Second):
			}
		}
		return platform.WorkloadResult{}, nil
	}
	if info, err := os.Lstat(root); err != nil || !info.IsDir() || !privateDirectory(info) || !engine.available(ctx) {
		return platform.WorkloadResult{}, os.ErrNotExist
	}
	switch request.Action {
	case "capabilities":
		return platform.WorkloadResult{}, nil
	case "inventory":
		return engine.inventory(ctx)
	}
	return engine.operate(ctx, request)
}

func (e workloadEngine) operate(ctx context.Context, request platform.WorkloadRequest) (platform.WorkloadResult, error) {
	var result platform.WorkloadResult
	directory := filepath.Join(e.root, "releases", request.ID)
	if err := createPrivateDirectory(filepath.Dir(directory)); err != nil {
		return result, err
	}
	if err := createPrivateDirectory(directory); err != nil {
		return result, err
	}
	stateFile := filepath.Join(directory, "workload.json")
	if request.Action == "status" || request.Action == "endpoint" || request.Action == "logs" {
		current, err := readWorkloadState(stateFile)
		if err != nil {
			return result, err
		}
		if request.Action == "logs" {
			return e.logs(ctx, directory, current)
		}
		return e.status(ctx, current, request.Action == "status")
	}

	unlock, err := operationLock(directory)
	if errors.Is(err, errBusy) {
		return result, platform.ErrWorkloadBusy
	}
	if err != nil {
		return result, err
	}
	defer unlock()
	current, err := readWorkloadState(stateFile)
	if err != nil {
		return result, err
	}
	if current.Staging != "" {
		e.stopBuild(ctx, current.Staging)
		for index := range current.StagingServices {
			e.stopBuild(ctx, serviceID(current.Staging, index))
		}
		if err := e.removeRelease(ctx, current.Staging, current.StagingServices); err != nil {
			return result, err
		}
		current.Staging, current.StagingServices = "", 0
		if err := writeWorkloadState(stateFile, current); err != nil {
			return result, err
		}
	}
	// A process can exit between the state rename and stopping the old container.
	if current.Previous != nil {
		running, _, _ := e.releaseRunning(ctx, current.Previous)
		if running {
			if err := e.stopRelease(ctx, current.Previous); err != nil {
				return result, err
			}
		}
	}

	switch request.Action {
	case "deploy":
		current, err = e.deploy(ctx, request, directory, stateFile, current)
	case "rollback":
		if current.Previous == nil {
			return result, platform.ErrWorkloadState
		}
		previous := current.Previous
		current, err = e.activate(ctx, stateFile, current, previous)
		if err != nil {
			e.stopCandidate(ctx, previous)
		}
	case "start", "stop", "restart":
		if current.Active == nil {
			return result, platform.ErrWorkloadState
		}
		err = e.lifecycle(ctx, current.Active, request.Action)
	}
	if err != nil {
		return result, err
	}
	return e.status(ctx, current, true)
}

func (e workloadEngine) deploy(ctx context.Context, request platform.WorkloadRequest, directory, stateFile string, current workloadState) (workloadState, error) {
	stage, err := os.MkdirTemp(directory, ".build-")
	if err != nil {
		return current, err
	}
	defer os.RemoveAll(stage)
	if err := copySourceTree(ctx, e.workspace, request.Folder, stage, true); err != nil {
		return current, errors.Join(platform.ErrWorkloadInvalid, err)
	}
	// Prefer the project's Dockerfile when present; otherwise use the runtime's default recipe.
	recipe := filepath.Join(stage, "Dockerfile")
	if info, statErr := os.Lstat(recipe); statErr == nil && info.Mode().IsRegular() {
	} else if body, ok := builtinRecipes[request.Config.Runtime]; ok {
		file, err := os.CreateTemp(directory, ".recipe-")
		if err != nil {
			return current, err
		}
		recipe = file.Name()
		defer os.Remove(recipe)
		_, writeErr := io.WriteString(file, body)
		if err := errors.Join(writeErr, file.Close()); err != nil {
			return current, err
		}
	} else {
		return current, platform.ErrWorkloadInvalid
	}
	if err := makeContainerSourceReadable(stage); err != nil {
		return current, err
	}

	candidate := workloadRelease{ID: rand.Text(), Config: *request.Config}
	if candidate.Config.Runtime == "stack" {
		services, err := loadStackServices(stage)
		if err != nil {
			return current, err
		}
		candidate.Services = services
	}
	current.Staging, current.StagingServices = candidate.ID, len(candidate.Services)
	if err := writeWorkloadState(stateFile, current); err != nil {
		return current, err
	}
	committed := false
	defer func() {
		if committed {
			return
		}
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 12*time.Second)
		defer cancel()
		if e.removeRelease(cleanup, candidate.ID, len(candidate.Services)) == nil {
			current.Staging, current.StagingServices = "", 0
			_ = writeWorkloadState(stateFile, current)
		}
	}()
	buildLog, err := e.buildRelease(ctx, &candidate, recipe, stage)
	if err := errors.Join(err, os.WriteFile(filepath.Join(directory, "build.log"), buildLog, 0600)); err != nil {
		return current, err
	}

	// Supplying values in a file keeps them out of command arguments and build instructions.
	env, err := os.CreateTemp(directory, ".environment-")
	if err != nil {
		return current, err
	}
	defer os.Remove(env.Name())
	writeErr := writeEnvironment(env, request.Environment, candidate.Config.Port)
	if err := errors.Join(writeErr, env.Close()); err != nil {
		return current, err
	}
	if err := e.createRelease(ctx, &candidate, request.Folder, env.Name()); err != nil {
		return current, err
	}
	next, err := e.activate(ctx, stateFile, current, &candidate)
	if err != nil {
		return current, err
	}
	committed = true
	if current.Previous != nil {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		_ = e.removeRelease(cleanup, current.Previous.ID, len(current.Previous.Services))
	}
	return next, nil
}

func makeContainerSourceReadable(root string) error {
	return filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || path == root {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		mode := os.FileMode(0644)
		if entry.IsDir() || info.Mode().Perm()&0100 != 0 {
			mode = 0755
		}
		return os.Chmod(path, mode)
	})
}

func writeEnvironment(w io.Writer, vars map[string]string, port int) error {
	if _, err := fmt.Fprintf(w, "PORT=%d\n", port); err != nil {
		return err
	}
	for key, value := range vars {
		if _, err := fmt.Fprintf(w, "%s=%s\n", key, value); err != nil {
			return err
		}
	}
	return nil
}

func containerName(id string) string { return "oppsai-" + strings.ToLower(id) }
func imageName(id string) string     { return "localhost/" + containerName(id) + ":release" }

func (e workloadEngine) remove(ctx context.Context, id string) error {
	_, containerErr := e.podman(ctx, "rm", "--ignore", "--force", "--volumes", "--time=3", containerName(id))
	_, imageErr := e.podman(ctx, "rmi", "--ignore", imageName(id))
	return errors.Join(containerErr, imageErr)
}

func (e workloadEngine) stopCandidate(ctx context.Context, release *workloadRelease) {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
	defer cancel()
	_ = e.stopRelease(cleanup, release)
}

func (e workloadEngine) activate(ctx context.Context, file string, current workloadState, target *workloadRelease) (workloadState, error) {
	if err := e.lifecycle(ctx, target, "start"); err != nil {
		return current, err
	}
	if err := ctx.Err(); err != nil {
		return current, err
	}
	next := workloadState{Active: target, Previous: current.Active}
	if err := writeWorkloadState(file, next); err != nil {
		return current, err
	}
	if current.Active != nil {
		e.stopCandidate(ctx, current.Active)
	}
	return next, nil
}

func (e workloadEngine) lifecycle(ctx context.Context, release *workloadRelease, action string) error {
	if action == "stop" || action == "restart" {
		running, _, err := e.releaseRunning(ctx, release)
		if err != nil {
			return err
		}
		if running {
			if err := e.stopRelease(ctx, release); err != nil {
				return err
			}
		}
		if action == "stop" {
			running, _, err = e.releaseRunning(ctx, release)
			if running && err == nil {
				return platform.ErrWorkloadState
			}
			return err
		}
	}
	args := []string{"start", containerName(release.ID)}
	if len(release.Services) > 0 {
		args = []string{"pod", "start", podName(release.ID)}
	}
	if _, err := e.podman(ctx, args...); err != nil {
		if len(release.Services) > 0 {
			e.stopCandidate(ctx, release)
		}
		return err
	}
	if !e.waitHealthy(ctx, release) {
		if len(release.Services) > 0 {
			e.stopCandidate(ctx, release)
		}
		return platform.ErrWorkloadHealth
	}
	return nil
}

func (e workloadEngine) running(ctx context.Context, id string) (bool, error) {
	out, err := e.podman(ctx, "inspect", "--type=container", "--format", "{{.State.Running}}", containerName(id))
	if err != nil {
		return false, err
	}
	switch strings.TrimSpace(out) {
	case "true":
		return true, nil
	case "false":
		return false, nil
	default:
		return false, platform.ErrWorkloadState
	}
}

func (e workloadEngine) status(ctx context.Context, current workloadState, verify bool) (platform.WorkloadResult, error) {
	var result platform.WorkloadResult
	if current.Previous != nil {
		result.Previous = current.Previous.ID
	}
	if current.Active == nil {
		return result, nil
	}
	result.Active = current.Active.ID
	var err error
	var ready bool
	result.Running, ready, err = e.releaseRunning(ctx, current.Active)
	if err != nil {
		return result, err
	}
	if ready {
		result.Port = e.port(ctx, current.Active)
		result.Verified = verify && checkWorkload(ctx, result.Port, current.Active.Config.HealthPath)
	}
	return result, nil
}

func (e workloadEngine) port(ctx context.Context, release *workloadRelease) int {
	name := containerName(release.ID)
	if len(release.Services) > 0 {
		raw, err := e.podman(ctx, "pod", "inspect", "--format", "{{.InfraContainerID}}", podName(release.ID))
		name = strings.TrimSpace(raw)
		if err != nil || !containerIDPattern.MatchString(name) {
			return 0
		}
	}
	out, err := e.podman(ctx, "port", name, strconv.Itoa(release.Config.Port)+"/tcp")
	host, service, parseErr := net.SplitHostPort(strings.TrimSpace(out))
	port, numberErr := strconv.Atoi(service)
	if err != nil || parseErr != nil || numberErr != nil || host != "127.0.0.1" || port < 1024 || port > 65535 {
		return 0
	}
	return port
}

func (e workloadEngine) waitHealthy(parent context.Context, release *workloadRelease) bool {
	ctx, cancel := context.WithTimeout(parent, 20*time.Second)
	defer cancel()
	ticker := time.NewTicker(400 * time.Millisecond)
	defer ticker.Stop()
	for {
		if _, ready, _ := e.releaseRunning(ctx, release); ready && checkWorkload(ctx, e.port(ctx, release), release.Config.HealthPath) {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-ticker.C:
		}
	}
}

func checkWorkload(ctx context.Context, port int, healthPath string) bool {
	if port == 0 {
		return false
	}
	client := http.Client{
		Timeout:       time.Second,
		Transport:     &http.Transport{DisableKeepAlives: true, MaxResponseHeaderBytes: 8 << 10},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:"+strconv.Itoa(port)+healthPath, nil)
	if err != nil {
		return false
	}
	response, err := client.Do(req)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	return response.StatusCode >= 200 && response.StatusCode < 300
}

func (e workloadEngine) logs(ctx context.Context, directory string, current workloadState) (platform.WorkloadResult, error) {
	build, err := os.ReadFile(filepath.Join(directory, "build.log"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return platform.WorkloadResult{}, err
	}
	var logs logTail
	if len(build) != 0 {
		_, _ = logs.Write(append([]byte("Latest build\n"), build...))
	}
	if current.Active != nil {
		output, err := e.podman(ctx, "logs", "--tail=150", containerName(current.Active.ID))
		if err != nil {
			return platform.WorkloadResult{}, err
		}
		_, _ = logs.Write([]byte("\nActive release\n" + output))
		for index, service := range current.Active.Services {
			output, err := e.podman(ctx, "logs", "--tail=50", containerName(serviceID(current.Active.ID, index)))
			if err != nil {
				output = "Logs unavailable"
			}
			_, _ = logs.Write([]byte("\n" + service + "\n" + output))
		}
	}
	return platform.WorkloadResult{Logs: strings.ToValidUTF8(string(logs), "�")}, nil
}

func readWorkloadState(path string) (workloadState, error) {
	var state workloadState
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return state, nil
	}
	if err != nil {
		return state, err
	}
	if err := json.Unmarshal(data, &state); err != nil {
		return state, err
	}
	for _, release := range []*workloadRelease{state.Active, state.Previous} {
		if release != nil && (!releasePattern.MatchString(release.ID) || !release.Config.Valid() ||
			release.Config.Runtime == "stack" && !platform.ValidStackServices(release.Services) ||
			release.Config.Runtime != "stack" && len(release.Services) != 0) {
			return state, platform.ErrWorkloadState
		}
	}
	if state.Staging != "" && !releasePattern.MatchString(state.Staging) ||
		state.StagingServices < 0 || state.StagingServices > platform.MaxStackServices ||
		state.Staging == "" && state.StagingServices != 0 {
		return state, platform.ErrWorkloadState
	}
	return state, nil
}

func writeWorkloadState(path string, state workloadState) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".state-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	writeErr := json.NewEncoder(file).Encode(state)
	if err := errors.Join(writeErr, file.Sync(), file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
