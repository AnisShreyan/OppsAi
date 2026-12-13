//go:build linux

package deployment

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"syscall"

	"golang.org/x/sys/unix"
)

const (
	maxEntries = 2048
	maxDepth   = 20
	maxBytes   = 48 << 20
	maxFile    = 12 << 20
)

type sourceTree struct {
	entries  int
	bytes    int64
	device   uint64
	workload bool
}

func privateDirectory(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Uid == uint32(os.Geteuid()) && info.Mode().Perm() == 0700
}

func operationLock(project string) (func(), error) {
	fd, err := unix.Open(filepath.Join(project, ".lock"), unix.O_RDWR|unix.O_CREAT|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, err
	}
	if err := unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		_ = unix.Close(fd)
		if errors.Is(err, unix.EWOULDBLOCK) {
			return nil, errBusy
		}
		return nil, err
	}
	return func() { _ = unix.Close(fd) }, nil
}

func publishRelease(source, target string) error {
	return unix.Renameat2(unix.AT_FDCWD, source, unix.AT_FDCWD, target, unix.RENAME_NOREPLACE)
}

func copyStaticTree(ctx context.Context, workspace, folder, destination string) error {
	return copySourceTree(ctx, workspace, folder, destination, false)
}

func copySourceTree(ctx context.Context, workspace, folder, destination string, workload bool) error {
	root, err := unix.Open(workspace, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return errInvalidSource
	}
	defer unix.Close(root)
	project, err := unix.Openat(root, folder, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return errInvalidSource
	}
	var info unix.Stat_t
	if err := unix.Fstat(project, &info); err != nil {
		_ = unix.Close(project)
		return errInvalidSource
	}
	tree := &sourceTree{device: info.Dev, workload: workload}
	return tree.copyDirectory(ctx, project, destination, 0)
}

// copyDirectory takes ownership of the directory descriptor.
func (tree *sourceTree) copyDirectory(ctx context.Context, dir int, destination string, depth int) error {
	file := os.NewFile(uintptr(dir), "source directory")
	defer file.Close()
	if depth > maxDepth {
		return errInvalidSource
	}
	var before unix.Stat_t
	if err := unix.Fstat(dir, &before); err != nil {
		return errInvalidSource
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		items, readErr := file.ReadDir(64)
		for _, item := range items {
			tree.entries++
			if tree.entries > maxEntries {
				return errInvalidSource
			}
			if !allowedName(item.Name()) && !(tree.workload && depth == 0 && item.Name() == ".dockerignore") {
				continue
			}
			if err := tree.copyEntry(ctx, dir, item.Name(), filepath.Join(destination, item.Name()), depth); err != nil {
				return err
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return errInvalidSource
		}
	}
	var after unix.Stat_t
	if err := unix.Fstat(dir, &after); err != nil || before.Ctim != after.Ctim || before.Mtim != after.Mtim {
		return errInvalidSource
	}
	return nil
}

func (tree *sourceTree) copyEntry(ctx context.Context, dir int, name, destination string, depth int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	fd, err := unix.Openat(dir, name, unix.O_PATH|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return errInvalidSource
	}
	defer unix.Close(fd)
	var info unix.Stat_t
	if err := unix.Fstat(fd, &info); err != nil || info.Dev != tree.device {
		return errInvalidSource
	}

	switch info.Mode & unix.S_IFMT {
	case unix.S_IFDIR:
		if err := os.Mkdir(destination, 0700); err != nil {
			return err
		}
		child, err := unix.Openat(fd, ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
		if err != nil {
			return errInvalidSource
		}
		return tree.copyDirectory(ctx, child, destination, depth+1)
	case unix.S_IFREG:
		if info.Nlink != 1 || info.Size < 0 || info.Size > maxFile || info.Size > maxBytes-tree.bytes {
			return errInvalidSource
		}
		tree.bytes += info.Size
		if err := copyRegularFile(ctx, fd, &info, destination); err != nil {
			return err
		}
		if tree.workload && info.Mode&0111 != 0 {
			return os.Chmod(destination, 0700)
		}
		return nil
	default:
		return errInvalidSource
	}
}

func copyRegularFile(ctx context.Context, pathFD int, info *unix.Stat_t, destination string) error {
	// Reopen the verified regular inode, not its mutable source name.
	source, err := os.Open("/proc/self/fd/" + strconv.Itoa(pathFD))
	if err != nil {
		return errInvalidSource
	}
	defer source.Close()
	target, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer target.Close()
	written, err := io.Copy(target, io.LimitReader(contextReader{ctx, source}, info.Size+1))
	if err != nil || written != info.Size {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errInvalidSource
	}
	var after unix.Stat_t
	if err := unix.Fstat(int(source.Fd()), &after); err != nil || after.Dev != info.Dev || after.Ino != info.Ino ||
		after.Nlink != 1 || after.Size != info.Size || after.Ctim != info.Ctim || after.Mtim != info.Mtim {
		return errInvalidSource
	}
	return target.Sync()
}

type contextReader struct {
	ctx context.Context
	io.Reader
}

func (r contextReader) Read(buffer []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(buffer)
}
