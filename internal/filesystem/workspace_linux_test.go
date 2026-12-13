//go:build linux

package filesystem

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func TestWorkspacePathBoundaries(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	secret := filepath.Join(outside, "outside.txt")
	if err := os.WriteFile(secret, []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(secret, filepath.Join(root, "hardlink")); err != nil {
		t.Fatal(err)
	}
	if err := unix.Mkfifo(filepath.Join(root, "pipe"), 0600); err != nil {
		t.Fatal(err)
	}

	raw, err := openWorkspace(root)
	if errors.Is(err, unix.ENOSYS) {
		t.Skip("kernel lacks openat2")
	}
	if err != nil {
		t.Fatal(err)
	}
	defer raw.close()
	entries, err := raw.list(".")
	if err != nil || len(entries) != 0 {
		t.Fatalf("protected entries were exposed: %+v, %v", entries, err)
	}
	for _, denied := range []string{"../outside.txt", "escape/outside.txt", "alias", "hardlink", "pipe"} {
		if file, err := raw.read(denied); err == nil {
			_ = file.Close()
			t.Errorf("file path %q was accessible", denied)
		}
	}
	if err := raw.put("escape/outside.txt", strings.NewReader("modified")); err == nil {
		t.Error("write followed symlink outside workspace")
	}
	if err := raw.apply(operation{Action: "chmod", Path: "alias", Mode: "0666"}); err == nil {
		t.Error("permission change followed a symlink")
	}
	if err := raw.apply(operation{Action: "move", Path: "alias", Destination: "renamed"}); err == nil {
		t.Error("a symlink was accepted as a move source")
	}
	info, err := os.Stat(secret)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("outside file was affected: %v, %v", info, err)
	}
	got, err := os.ReadFile(secret)
	if err != nil || string(got) != "outside" {
		t.Fatalf("outside file was modified: %q, %v", got, err)
	}
}

func TestWorkspaceDoesNotCrossBindMount(t *testing.T) {
	if os.Getenv("OPPSAI_LINUX_TEST_USERS") != "1" {
		t.Skip("requires a disposable Linux guest with mount permissions")
	}
	root, outside := t.TempDir(), t.TempDir()
	mount := filepath.Join(root, "mounted")
	if err := os.Mkdir(mount, 0755); err != nil {
		t.Fatal(err)
	}
	if err := unix.Mount(outside, mount, "", unix.MS_BIND, ""); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := unix.Unmount(mount, 0); err != nil {
			t.Error(err)
		}
	})
	raw, err := openWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.close()
	if entries, err := raw.list("."); err != nil || len(entries) != 0 {
		t.Fatalf("bind mount was listed: %+v, %v", entries, err)
	}
	if err := raw.apply(operation{Action: "move", Path: "mounted", Destination: "moved"}); !errors.Is(err, unix.EXDEV) {
		t.Fatalf("bind mount move returned %v", err)
	}
}

func TestWorkspaceStreamingOperations(t *testing.T) {
	raw, err := openWorkspace(t.TempDir())
	if errors.Is(err, unix.ENOSYS) {
		t.Skip("kernel lacks openat2")
	}
	if err != nil {
		t.Fatal(err)
	}
	defer raw.close()
	if err := raw.apply(operation{Action: "mkdir", Path: "src"}); err != nil {
		t.Fatal(err)
	}
	if err := raw.put("src/report", strings.NewReader("first")); err != nil {
		t.Fatal(err)
	}
	if err := raw.put("src/report", strings.NewReader("updated")); err != nil {
		t.Fatal(err)
	}
	if err := raw.apply(operation{Action: "chmod", Path: "src/report", Mode: "0640"}); err != nil {
		t.Fatal(err)
	}
	children, err := raw.list("src")
	if err != nil || len(children) != 1 || children[0].Mode != "0640" {
		t.Fatalf("file mode was not updated: %+v %v", children, err)
	}
	if err := raw.apply(operation{Action: "copy", Path: "src/report", Destination: "copy"}); err != nil {
		t.Fatal(err)
	}
	if err := raw.apply(operation{Action: "rename", Path: "src/report", Destination: "copy"}); !errors.Is(err, os.ErrExist) {
		t.Errorf("rename overwrite returned %v", err)
	}
	if err := raw.apply(operation{Action: "delete", Path: "src"}); !errors.Is(err, unix.ENOTEMPTY) {
		t.Errorf("delete nonempty directory returned %v", err)
	}
	got, err := raw.read("copy")
	if err != nil {
		t.Fatal(err)
	}
	defer got.Close()
	data, err := io.ReadAll(got)
	if err != nil || string(data) != "updated" {
		t.Fatalf("copy returned %q, %v", data, err)
	}
}

func TestProtectedNames(t *testing.T) {
	for _, name := range []string{"..", "/etc/passwd", "x/../../a", "x/.git/config", ".ssh/key", "x/.env", "x/.env.production", ".NPMRC", "x/auth.pem", ".oppsai", "project/.oppsai/private", ".oppsai-write-abcd", "x\nsecret"} {
		if safePath(name, false) {
			t.Errorf("protected path %q was accepted", name)
		}
	}
	for _, name := range []string{".gitignore", ".github/workflows", "hidden/.editorconfig", "app config.json"} {
		if !safePath(name, false) {
			t.Errorf("permitted path %q was rejected", name)
		}
	}
}
