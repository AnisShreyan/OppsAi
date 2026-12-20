//go:build linux

package projects

import (
	"context"
	"crypto/rand"
	"os"
	"strings"
)

func (h Handler) publishDraft(ctx context.Context, name, target, kind string, files []draftFile) (Project, error) {
	workspace, err := os.OpenRoot(h.Workspace)
	if err != nil {
		return Project{}, err
	}
	defer workspace.Close()
	private, err := workspaceStageRoot(workspace)
	if err != nil {
		return Project{}, err
	}
	defer private.Close()
	stage := rand.Text()
	if err := private.Mkdir(stage, 0700); err != nil {
		return Project{}, err
	}
	defer private.RemoveAll(stage)
	root, err := private.OpenRoot(stage)
	if err != nil {
		return Project{}, err
	}
	defer root.Close()
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return Project{}, err
		}
		for offset := 0; ; {
			index := strings.IndexByte(file.Path[offset:], '/')
			if index < 0 {
				break
			}
			offset += index
			if err := sharedDirectory(root, file.Path[:offset]); err != nil {
				return Project{}, err
			}
			offset++
		}
		if err := writeCloneFile(root, file.Path, false, strings.NewReader(file.Content)); err != nil {
			return Project{}, err
		}
	}
	projectRuntime := kind
	if kind == "container" {
		projectRuntime = "docker"
	}
	return h.publishProject(ctx, name, target, projectRuntime, workspace, private, stage, root)
}
