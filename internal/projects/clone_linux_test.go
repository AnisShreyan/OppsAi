//go:build linux

package projects

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/AnisShreyan/OppsAi/internal/database"
)

func TestMaterializeGitWorktree(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	worktree := gitTree(t,
		[]*tar.Header{
			{Name: "src/", Typeflag: tar.TypeDir, Mode: 0755},
			{Name: "src/run.sh", Typeflag: tar.TypeReg, Mode: 0755, Size: 2},
		}, []byte("ok"),
	)
	if err := materializeArchive(context.Background(), root, worktree); err != nil {
		t.Fatal(err)
	}
	file, err := root.ReadFile("src/run.sh")
	if string(file) != "ok" || err != nil {
		t.Fatalf("worktree file = %q, %v", file, err)
	}
	info, err := root.Stat("src/run.sh")
	if err != nil || info.Mode().Perm() != 0770 {
		t.Fatalf("trusted executable permissions = %v, %v", info, err)
	}
}

func TestRejectUnsafeGitArchiveEntries(t *testing.T) {
	for _, name := range []string{"../outside", "/absolute", "sub/.git/config", "sub/.oppsai/config"} {
		t.Run(name, func(t *testing.T) {
			root, err := os.OpenRoot(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			worktree := gitTree(t, []*tar.Header{{Name: name, Typeflag: tar.TypeReg, Mode: 0644}}, nil)
			if err := materializeArchive(context.Background(), root, worktree); !errors.Is(err, errCloneFailed) {
				t.Fatalf("expected reserved archive entry to fail, got %v", err)
			}
		})
	}
}

func TestPublishCloneDoesNotReplaceExistingFolder(t *testing.T) {
	workspace, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer workspace.Close()
	stage, err := workspaceStageRoot(workspace)
	if err != nil {
		t.Fatal(err)
	}
	defer stage.Close()
	if err := stage.Mkdir("fresh", 0700); err != nil {
		t.Fatal(err)
	}
	if err := workspace.Mkdir("existing", 0700); err != nil {
		t.Fatal(err)
	}
	if err := renameClone(stage, "fresh", workspace, "existing"); !errors.Is(err, pathConflict) {
		t.Fatalf("expected publish conflict, got %v", err)
	}
	if _, err := stage.Stat("fresh"); err != nil {
		t.Fatal(err)
	}
	if err := renameClone(stage, "fresh", workspace, "imported"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(workspace.Name(), "imported")); err != nil {
		t.Fatal(err)
	}
}

func gitTree(t *testing.T, entries []*tar.Header, payload []byte) *bytes.Reader {
	t.Helper()
	var buffer bytes.Buffer
	archive := tar.NewWriter(&buffer)
	for _, header := range entries {
		if err := archive.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if header.Size > 0 {
			if _, err := archive.Write(payload); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return bytes.NewReader(buffer.Bytes())
}

func TestPublicHTTPSCloneIntegration(t *testing.T) {
	if os.Getenv("OPPSAI_TEST_PUBLIC_GIT") != "1" {
		t.Skip("enable only in an isolated environment with Git and public HTTPS")
	}
	workspace := t.TempDir()
	state := t.TempDir()
	if err := os.Chmod(state, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(filepath.Join(state, "oppsai.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	h := Handler{DB: db, Workspace: workspace, PrivateDir: state}
	project, err := h.clone(context.Background(), "Hello World", "hello-world", "https://github.com/octocat/Hello-World.git")
	if err != nil {
		t.Fatal(err)
	}
	if project.Name != "Hello World" || project.Path != "hello-world" {
		t.Fatalf("unexpected clone response: %+v", project)
	}
	payload, err := os.ReadFile(filepath.Join(workspace, project.Path, "README"))
	if err != nil || len(payload) == 0 {
		t.Fatalf("expected cloned README: %v", err)
	}
	meta, err := os.ReadFile(filepath.Join(workspace, project.Path, ".git", "config"))
	if err != nil || !bytes.Contains(meta, []byte("https://github.com/octocat/Hello-World.git")) || bytes.Contains(meta, []byte("oppsai:")) {
		t.Fatalf("expected original HTTPS origin without relay credentials: %v", err)
	}
	if _, err := h.clone(context.Background(), "Duplicate", "hello-world", "https://github.com/octocat/Hello-World.git"); !errors.Is(err, pathConflict) {
		t.Fatalf("expected duplicate project path to be rejected: %v", err)
	}
}

func TestPublishDraftRegistersCompleteSource(t *testing.T) {
	workspace := t.TempDir()
	store, err := database.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	h := Handler{DB: store, Workspace: workspace}
	ctx := context.Background()
	files := []draftFile{
		{Path: "Dockerfile", Content: "FROM scratch"},
		{Path: "oppsai-stack.json", Content: `{"services":["worker"]}`},
		{Path: "services/worker/Dockerfile", Content: "FROM scratch"},
		{Path: "services/worker/src/config/app.txt", Content: "reviewed"},
	}
	project, err := h.publishDraft(ctx, "Stack test", "test-stack", "stack", files)
	if err != nil || project.Runtime != "stack" {
		t.Fatalf("publish draft: %+v, %v", project, err)
	}
	if count := h.Count(ctx); count == nil || *count != 1 {
		t.Fatalf("project registration count: %v", count)
	}
	for _, file := range files {
		path := filepath.Join(workspace, project.Path, file.Path)
		data, err := os.ReadFile(path)
		if err != nil || string(data) != file.Content {
			t.Fatalf("read %s: %q, %v", file.Path, data, err)
		}
	}
	if _, err := h.publishDraft(ctx, "Other", project.Path, "static", []draftFile{
		{Path: "index.html", Content: "replacement"},
	}); !errors.Is(err, pathConflict) {
		t.Fatalf("expected draft conflict: %v", err)
	}
	if _, err := os.Stat(filepath.Join(workspace, project.Path, "index.html")); !os.IsNotExist(err) {
		t.Fatalf("conflicting draft modified project: %v", err)
	}
}
