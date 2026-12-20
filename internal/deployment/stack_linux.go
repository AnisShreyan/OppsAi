//go:build linux

package deployment

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"

	"github.com/AnisShreyan/OppsAi/internal/platform"
)

var containerIDPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

func podName(id string) string              { return containerName(id) + "-pod" }
func serviceID(id string, index int) string { return id + "-svc-" + strconv.Itoa(index+1) }

func loadStackServices(stage string) ([]string, error) {
	file, err := os.Open(filepath.Join(stage, platform.StackManifestName))
	if err != nil {
		return nil, platform.ErrWorkloadInvalid
	}
	defer file.Close()
	manifest, err := platform.ReadStackManifest(file)
	if err != nil {
		return nil, err
	}
	for _, name := range manifest.Services {
		recipe := filepath.Join(stage, "services", name, "Dockerfile")
		if info, err := os.Lstat(recipe); err != nil || !info.Mode().IsRegular() {
			return nil, platform.ErrWorkloadInvalid
		}
	}
	return manifest.Services, nil
}

func (e workloadEngine) buildRelease(ctx context.Context, release *workloadRelease, recipe, stage string) ([]byte, error) {
	output, err := e.build(ctx, release.ID, recipe, stage)
	var logs logTail
	_, _ = logs.Write([]byte(output))
	if err != nil {
		return logs, err
	}
	for index, name := range release.Services {
		source := filepath.Join(stage, "services", name)
		output, err = e.build(ctx, serviceID(release.ID, index), filepath.Join(source, "Dockerfile"), source)
		_, _ = fmt.Fprintf(&logs, "\nService %s\n%s", name, output)
		if err != nil {
			return logs, err
		}
	}
	return logs, nil
}

func (e workloadEngine) createRelease(ctx context.Context, release *workloadRelease, folder, env string) error {
	publish := "127.0.0.1::" + strconv.Itoa(release.Config.Port)
	if len(release.Services) == 0 {
		return e.createContainer(ctx, release.ID, folder, "app", "--publish", publish, "--env-file", env)
	}
	pod := podName(release.ID)
	if _, err := e.podman(ctx, "pod", "create", "--name", pod, "--share=net", "--publish", publish); err != nil {
		return err
	}
	for index, name := range release.Services {
		if err := e.createContainer(ctx, serviceID(release.ID, index), folder, name, "--pod", pod, "--image-volume=ignore"); err != nil {
			return err
		}
	}
	return e.createContainer(ctx, release.ID, folder, "app", "--pod", pod, "--image-volume=ignore", "--env-file", env)
}

func (e workloadEngine) createContainer(ctx context.Context, id, folder, service string, options ...string) error {
	args := []string{"create", "--name", containerName(id), "--pull=never",
		"--label", inventoryProjectLabel + "=" + folder, "--label", inventoryServiceLabel + "=" + service,
		"--cap-drop=all", "--security-opt=no-new-privileges", "--user=65532:65532",
		"--pids-limit=128", "--memory=512m", "--cpus=1", "--no-healthcheck",
		"--log-driver=k8s-file", "--log-opt=max-size=1m"}
	_, err := e.podman(ctx, append(append(args, options...), imageName(id))...)
	return err
}

func (e workloadEngine) removeRelease(ctx context.Context, id string, services int) error {
	if services == 0 {
		return e.remove(ctx, id)
	}
	if _, err := e.podman(ctx, "pod", "rm", "--ignore", "--force", "--time=3", podName(id)); err != nil {
		return err
	}
	var result error
	for index := range services {
		_, err := e.podman(ctx, "rmi", "--ignore", imageName(serviceID(id, index)))
		result = errors.Join(result, err)
	}
	_, err := e.podman(ctx, "rmi", "--ignore", imageName(id))
	return errors.Join(result, err)
}

func (e workloadEngine) stopRelease(ctx context.Context, release *workloadRelease) error {
	args := []string{"stop", "--ignore", "--time=3", containerName(release.ID)}
	if len(release.Services) > 0 {
		args = []string{"pod", "stop", "--ignore", "--time=3", podName(release.ID)}
	}
	_, err := e.podman(ctx, args...)
	return err
}

func (e workloadEngine) releaseRunning(ctx context.Context, release *workloadRelease) (any, all bool, err error) {
	primary, err := e.running(ctx, release.ID)
	if err != nil {
		return false, false, err
	}
	any, all = primary, primary
	for index := range release.Services {
		running, err := e.running(ctx, serviceID(release.ID, index))
		if err != nil {
			return any, false, err
		}
		any, all = any || running, all && running
	}
	return any, all, nil
}
