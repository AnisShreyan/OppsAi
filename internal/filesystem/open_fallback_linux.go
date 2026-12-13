//go:build linux

package filesystem

import (
	"strings"

	"golang.org/x/sys/unix"
)

func openAbsoluteDirectoryFallback(name string) (int, error) {
	// A configured workspace may itself reside on a separate mounted volume.
	root, err := unix.Open("/", unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return -1, err
	}
	defer unix.Close(root)
	return openFallback(root, strings.TrimPrefix(name, "/"), unix.O_RDONLY|unix.O_DIRECTORY, false)
}

// openFallback opens each component relative to a pinned descriptor. Untrusted
// names never go through a second pathname lookup after their parent is open.
func openFallback(root int, name string, flags int, sameMount bool) (int, error) {
	if flags&^(unix.O_PATH|unix.O_DIRECTORY|unix.O_NONBLOCK|unix.O_CLOEXEC) != 0 {
		return -1, unix.EINVAL
	}
	var rootMount uint64
	if sameMount {
		var err error
		rootMount, err = mountID(root)
		if err != nil {
			return -1, err
		}
	}
	current := root
	defer func() {
		if current != root {
			_ = unix.Close(current)
		}
	}()
	parts := strings.Split(name, "/")
	for index, part := range parts {
		last := index == len(parts)-1
		if part == "" || part == ".." || (part == "." && len(parts) != 1) {
			return -1, errPath
		}
		openFlags := unix.O_PATH
		if last {
			openFlags = flags
		}
		fd, err := unix.Openat(current, part, openFlags|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err != nil {
			return -1, err
		}
		err = checkOpenedComponent(fd, rootMount, sameMount, !last || flags&unix.O_DIRECTORY != 0)
		if err != nil {
			_ = unix.Close(fd)
			return -1, err
		}
		if last {
			return fd, nil
		}
		if current != root {
			_ = unix.Close(current)
		}
		current = fd
	}
	return -1, errPath
}

func checkOpenedComponent(fd int, rootMount uint64, sameMount, directory bool) error {
	var info unix.Stat_t
	if err := unix.Fstat(fd, &info); err != nil {
		return err
	}
	kind := info.Mode & unix.S_IFMT
	if kind == unix.S_IFLNK {
		return unix.ELOOP
	}
	if sameMount {
		id, err := mountID(fd)
		if err != nil {
			return err
		}
		if id != rootMount {
			return unix.EXDEV
		}
	}
	if directory && kind != unix.S_IFDIR {
		return unix.ENOTDIR
	}
	return nil
}

func mountID(fd int) (uint64, error) {
	var info unix.Statx_t
	if err := unix.Statx(fd, "", unix.AT_EMPTY_PATH|unix.AT_SYMLINK_NOFOLLOW, unix.STATX_MNT_ID, &info); err != nil {
		return 0, err
	}
	if info.Mask&unix.STATX_MNT_ID == 0 {
		return 0, errUnsupported
	}
	return info.Mnt_id, nil
}
