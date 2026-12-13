//go:build !linux

package projects

import (
	"context"
	"errors"
	"os"
)

func (Handler) canClone() bool { return false }

func (Handler) clone(context.Context, string, string, string) (Project, error) {
	return Project{}, errCloneUnavailable
}

func createEmptyProject(root *os.Root, target string) error {
	if err := root.Mkdir(target, 0770); err != nil {
		if errors.Is(err, os.ErrExist) {
			return pathConflict
		}
		return err
	}
	dir, err := root.Open(target)
	if err != nil {
		return err
	}
	return errors.Join(dir.Chmod(0770), dir.Close())
}
