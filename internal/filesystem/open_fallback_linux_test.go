//go:build linux

package filesystem

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/unix"
)

func TestDescriptorFallbackRejectsSymlinksAndDotDot(t *testing.T) {
	rootName := t.TempDir()
	if err := os.Mkdir(filepath.Join(rootName, "directory"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootName, "directory", "file"), []byte("sample"), 0600); err != nil {
		t.Fatal(err)
	}
	for name, target := range map[string]string{"symlink": "directory", "file-alias": "directory/file"} {
		if err := os.Symlink(target, filepath.Join(rootName, name)); err != nil {
			t.Fatal(err)
		}
	}
	root, err := openAbsoluteDirectoryFallback(rootName)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(root)
	fd, err := openFallback(root, "directory/file", unix.O_PATH, true)
	if err != nil {
		t.Fatal(err)
	}
	_ = unix.Close(fd)
	for _, name := range []string{"symlink", "symlink/file", "file-alias"} {
		if child, err := openFallback(root, name, unix.O_PATH, true); !errors.Is(err, unix.ELOOP) {
			if err == nil {
				_ = unix.Close(child)
			}
			t.Errorf("%q: got %v, expected a rejected symlink", name, err)
		}
	}
	for _, name := range []string{"../", "directory/../directory", "/directory", "directory//file"} {
		if child, err := openFallback(root, name, unix.O_PATH, true); !errors.Is(err, errPath) {
			if err == nil {
				_ = unix.Close(child)
			}
			t.Errorf("%q: got %v, expected a rejected path", name, err)
		}
	}
	if child, err := openAbsoluteDirectoryFallback(filepath.Join(rootName, "symlink")); err == nil {
		_ = unix.Close(child)
		t.Error("absolute workspace root symlink was accepted")
	}
}

func TestDescriptorFallbackRejectsMountBoundaries(t *testing.T) {
	root, err := unix.Open("/", unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(root)
	proc, err := openAbsoluteDirectoryFallback("/proc")
	if err != nil {
		t.Fatalf("configured root could not cross mount boundary: %v", err)
	}
	defer unix.Close(proc)
	rootID, err := mountID(root)
	if err != nil {
		t.Fatal(err)
	}
	procID, err := mountID(proc)
	if err != nil {
		t.Fatal(err)
	}
	if rootID == procID {
		t.Skip("Linux environment does not have a separate proc mount")
	}
	if child, err := openFallback(root, "proc", unix.O_PATH, true); !errors.Is(err, unix.EXDEV) {
		if err == nil {
			_ = unix.Close(child)
		}
		t.Fatalf("got %v, expected a rejected mount boundary", err)
	}
}

func TestWorkspaceWithOpenat2Filtered(t *testing.T) {
	rootName := t.TempDir()
	result := make(chan error, 1)
	go func() {
		// Seccomp is irreversible. When this goroutine exits with the
		// thread locked, Go discards the thread and its filter.
		runtime.LockOSThread()
		if err := blockOpenat2(); err != nil {
			result <- err
			return
		}
		work, err := openWorkspace(rootName)
		if err == nil {
			defer work.close()
			err = work.put("probe.txt", strings.NewReader("written using fallback"))
		}
		if err == nil {
			items, listErr := work.list(".")
			err = listErr
			if listErr == nil && (len(items) != 1 || items[0].Name != "probe.txt") {
				err = errors.New("fallback listing did not return the uploaded file")
			}
		}
		result <- err
	}()
	if err := <-result; err != nil {
		t.Fatal(err)
	}
}

func blockOpenat2() error {
	filter := []unix.SockFilter{
		{Code: unix.BPF_LD | unix.BPF_W | unix.BPF_ABS},
		{Code: unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K, Jf: 1, K: unix.SYS_OPENAT2},
		{Code: unix.BPF_RET | unix.BPF_K, K: unix.SECCOMP_RET_ERRNO | uint32(unix.ENOSYS)},
		{Code: unix.BPF_RET | unix.BPF_K, K: unix.SECCOMP_RET_ALLOW},
	}
	program := unix.SockFprog{Len: uint16(len(filter)), Filter: &filter[0]}
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return err
	}
	err := unix.Prctl(unix.PR_SET_SECCOMP, unix.SECCOMP_MODE_FILTER, uintptr(unsafe.Pointer(&program)), 0, 0)
	runtime.KeepAlive(program)
	return err
}
