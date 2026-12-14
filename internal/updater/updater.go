package updater

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

const installRoot = "/usr/local/lib/oppsai"

func RunInstalled(args ...string) error {
	if os.Getuid() != 0 || os.Geteuid() != 0 {
		return errors.New("installer operation requires root")
	}
	for _, path := range []string{"/usr", "/usr/local", "/usr/local/lib", installRoot, filepath.Join(installRoot, "releases")} {
		if err := checkRootPath(path, os.ModeDir); err != nil {
			return err
		}
	}
	current, err := os.Readlink(filepath.Join(installRoot, "current"))
	if err != nil {
		return fmt.Errorf("read installed release pointer: %w", err)
	}
	if filepath.Dir(current) != "releases" || filepath.Clean(current) != current {
		return errors.New("invalid installed release pointer")
	}
	directory := filepath.Join(installRoot, current)
	if err := checkRootPath(directory, os.ModeDir); err != nil {
		return err
	}
	installer := filepath.Join(directory, "install.sh")
	if err := checkRootPath(installer, 0); err != nil {
		return err
	}
	environment := []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C", "LC_ALL=C"}
	return syscall.Exec(installer, append([]string{installer}, args...), environment)
}

func checkRootPath(path string, wantType os.FileMode) error {
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("inspect installed path %s: %w", path, err)
	}
	if info.Mode().Type() != wantType || info.Sys().(*syscall.Stat_t).Uid != 0 || info.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("unsafe installed path %s: expected a root-owned path without group or other writes", path)
	}
	return nil
}
