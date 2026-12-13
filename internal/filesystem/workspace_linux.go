//go:build linux

package filesystem

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const (
	maxEntries = 4096
	resolve    = unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_XDEV
)

type view struct{ root int }

func openWorkspace(root string) (workspaceView, error) {
	if !filepath.IsAbs(root) || filepath.Clean(root) != root || root == "/" {
		return nil, errPath
	}
	for _, sensitive := range []string{"/proc", "/sys", "/dev", "/etc", "/run", "/root", "/boot", "/var/lib/oppsai", "/var/lib/oppsai-shell"} {
		// A separately configured workspace under the state directory may only
		// use the dedicated workspace subdirectory.
		if sensitive == "/var/lib/oppsai" && (root == "/var/lib/oppsai/workspace" || strings.HasPrefix(root, "/var/lib/oppsai/workspace/")) {
			continue
		}
		if root == sensitive || strings.HasPrefix(root, sensitive+"/") {
			return nil, errPath
		}
	}
	fd, err := unix.Openat2(unix.AT_FDCWD, root, &unix.OpenHow{
		Flags: unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC, Resolve: unix.RESOLVE_NO_SYMLINKS,
	})
	if errors.Is(err, unix.ENOSYS) {
		fd, err = openAbsoluteDirectoryFallback(root)
	}
	if err != nil {
		return nil, err
	}
	return &view{root: fd}, nil
}

func (v *view) close() { _ = unix.Close(v.root) }

func platformStatus(err error) (int, string) {
	switch {
	case errors.Is(err, unix.ENOSYS):
		return http.StatusNotImplemented, errUnsupported.Error()
	case errors.Is(err, unix.ELOOP), errors.Is(err, unix.EXDEV):
		return http.StatusForbidden, "symbolic links and mount boundaries are protected"
	case errors.Is(err, unix.ENOTEMPTY), errors.Is(err, unix.EBUSY):
		return http.StatusConflict, "directory is not empty or is in use"
	case errors.Is(err, unix.ENOTDIR), errors.Is(err, unix.EISDIR):
		return http.StatusBadRequest, "unexpected workspace path type"
	case errors.Is(err, unix.ENOSPC), errors.Is(err, unix.EDQUOT):
		return http.StatusInsufficientStorage, "workspace storage is full"
	default:
		return http.StatusInternalServerError, "workspace operation failed"
	}
}

func (v *view) open(name string, flags int) (int, error) {
	return openWithin(v.root, name, flags)
}

func openWithin(dir int, name string, flags int) (int, error) {
	if flags&unix.O_PATH == 0 {
		flags |= unix.O_NONBLOCK
	}
	fd, err := unix.Openat2(dir, name, &unix.OpenHow{
		Flags: uint64(flags | unix.O_CLOEXEC), Resolve: resolve,
	})
	if errors.Is(err, unix.ENOSYS) {
		return openFallback(dir, name, flags, true)
	}
	return fd, err
}

func (v *view) list(name string) ([]entry, error) {
	fd, err := v.open(name, unix.O_RDONLY|unix.O_DIRECTORY)
	if err != nil {
		return nil, err
	}
	folder := os.NewFile(uintptr(fd), name)
	defer folder.Close()
	items, err := folder.ReadDir(maxEntries + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if len(items) > maxEntries {
		return nil, errTooLarge
	}
	result := make([]entry, 0, len(items))
	for _, item := range items {
		if !safePath(item.Name(), false) {
			continue
		}
		var stat unix.Stat_t
		if err := unix.Fstatat(fd, item.Name(), &stat, unix.AT_SYMLINK_NOFOLLOW); err != nil {
			continue
		}
		kind := "directory"
		if regular(stat) {
			kind = "file"
		} else if stat.Mode&unix.S_IFMT != unix.S_IFDIR {
			continue
		}
		result = append(result, entry{
			Name: item.Name(), Path: path.Join(name, item.Name()), Type: kind, Size: stat.Size,
			Mode: fmt.Sprintf("%04o", stat.Mode&0777), ModifiedAt: time.Unix(stat.Mtim.Sec, stat.Mtim.Nsec).UTC(),
			UID: stat.Uid, GID: stat.Gid,
		})
	}
	slices.SortFunc(result, func(a, b entry) int {
		if a.Type != b.Type {
			return strings.Compare(a.Type, b.Type)
		}
		return strings.Compare(a.Name, b.Name)
	})
	return result, nil
}

func regular(stat unix.Stat_t) bool {
	return stat.Mode&unix.S_IFMT == unix.S_IFREG && stat.Nlink == 1
}

func (v *view) read(name string) (*os.File, error) {
	fd, err := openRegular(v.root, name, unix.O_RDONLY)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), name), nil
}

func openRegular(dir int, name string, flags int) (int, error) {
	fd, err := openWithin(dir, name, unix.O_PATH)
	if err != nil {
		return -1, err
	}
	defer unix.Close(fd)
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		return -1, err
	}
	if !regular(stat) {
		return -1, errType
	}
	// Open the already validated inode. A path replacement can neither
	// redirect this operation nor cause it to open a device or FIFO.
	return unix.Open(procDescriptor(fd), flags|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
}

func procDescriptor(fd int) string { return fmt.Sprintf("/proc/self/fd/%d", fd) }

func (v *view) put(name string, source io.Reader) error {
	dir, err := v.open(path.Dir(name), unix.O_RDONLY|unix.O_DIRECTORY)
	if err != nil {
		return err
	}
	defer unix.Close(dir)
	name = path.Base(name)
	var existing unix.Stat_t
	err = unix.Fstatat(dir, name, &existing, unix.AT_SYMLINK_NOFOLLOW)
	mode := uint32(0660)
	switch {
	case errors.Is(err, unix.ENOENT):
		return writeFile(dir, name, source, mode, true)
	case err != nil:
		return err
	case !regular(existing):
		return errType
	}
	// Require actual POSIX write access to the file as well as the ability
	// to replace it in its parent. Replacement creates a dashboard-owned file.
	fd, err := openRegular(dir, name, unix.O_WRONLY)
	if err != nil {
		return err
	}
	var writable unix.Stat_t
	err = unix.Fstat(fd, &writable)
	_ = unix.Close(fd)
	if err != nil {
		return err
	}
	if !regular(writable) || existing.Dev != writable.Dev || existing.Ino != writable.Ino {
		return errType
	}
	return writeFile(dir, name, source, existing.Mode&0777&^0002, false)
}

func writeFile(dir int, name string, source io.Reader, mode uint32, noReplace bool) error {
	var entropy [16]byte
	if _, err := rand.Read(entropy[:]); err != nil {
		return err
	}
	temporary := ".oppsai-write-" + hex.EncodeToString(entropy[:])
	fd, err := unix.Openat(dir, temporary, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0600)
	if err != nil {
		return err
	}
	defer unix.Unlinkat(dir, temporary, 0)
	file := os.NewFile(uintptr(fd), temporary)
	defer file.Close()
	written, err := io.Copy(file, io.LimitReader(source, maxTransfer+1))
	if err != nil {
		return err
	}
	if written > maxTransfer {
		return errTooLarge
	}
	if err := file.Chmod(os.FileMode(mode)); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if noReplace {
		err = unix.Renameat2(dir, temporary, dir, name, unix.RENAME_NOREPLACE)
	} else {
		err = unix.Renameat(dir, temporary, dir, name)
	}
	if err != nil {
		return err
	}
	return unix.Fsync(dir)
}

func inspect(dir int, name string) (unix.Stat_t, error) {
	var info unix.Stat_t
	if err := unix.Fstatat(dir, name, &info, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return info, err
	}
	if info.Mode&unix.S_IFMT != unix.S_IFDIR && !regular(info) {
		return info, errType
	}
	return info, nil
}

func (v *view) apply(spec operation) error {
	src, err := v.open(path.Dir(spec.Path), unix.O_RDONLY|unix.O_DIRECTORY)
	if err != nil {
		return err
	}
	defer unix.Close(src)
	name := path.Base(spec.Path)
	switch spec.Action {
	case "mkdir":
		return unix.Mkdirat(src, name, 0770)
	case "create":
		return writeFile(src, name, strings.NewReader(""), 0660, true)
	}
	info, err := inspect(src, name)
	if err != nil {
		return err
	}
	switch spec.Action {
	case "delete":
		flag := 0
		if info.Mode&unix.S_IFMT == unix.S_IFDIR {
			flag = unix.AT_REMOVEDIR
		}
		return unix.Unlinkat(src, name, flag)
	case "chmod":
		return v.chmod(spec.Path, spec.Mode)
	}
	dst, err := v.open(path.Dir(spec.Destination), unix.O_RDONLY|unix.O_DIRECTORY)
	if err != nil {
		return err
	}
	defer unix.Close(dst)
	destination := path.Base(spec.Destination)
	if spec.Action == "copy" {
		file, err := v.read(spec.Path)
		if err != nil {
			return err
		}
		defer file.Close()
		return writeFile(dst, destination, file, info.Mode&0777&^0002, true)
	}
	return unix.Renameat2(src, name, dst, destination, unix.RENAME_NOREPLACE)
}

func (v *view) chmod(name, requested string) error {
	mode, err := permission(requested)
	if err != nil {
		return err
	}
	fd, err := v.open(name, unix.O_PATH)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	var info unix.Stat_t
	if err := unix.Fstat(fd, &info); err != nil {
		return err
	}
	if info.Mode&unix.S_IFMT == unix.S_IFDIR {
		if info.Mode&unix.S_ISGID != 0 {
			mode |= unix.S_ISGID
		}
	} else if !regular(info) {
		return errType
	}
	return unix.Chmod(procDescriptor(fd), uint32(mode))
}
