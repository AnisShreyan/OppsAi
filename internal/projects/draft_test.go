package projects

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDraftFileBoundaries(t *testing.T) {
	stack := []draftFile{
		{Path: "Dockerfile", Content: "FROM scratch"},
		{Path: "oppsai-stack.json", Content: `{"services":["worker"]}`},
		{Path: "services/worker/Dockerfile", Content: "FROM scratch"},
	}
	if !validDraft("stack", stack) {
		t.Fatal("rejected a valid managed stack draft")
	}
	for _, file := range []string{"../outside", "/etc/passwd", "a/.git/config", "a/.oppsai/x", "services/worker/dockerfile", "services"} {
		if validDraft("stack", append(stack, draftFile{Path: file, Content: "text"})) {
			t.Errorf("accepted unsafe or conflicting path %q", file)
		}
	}
	if validDraft("stack", stack[:2]) {
		t.Fatal("accepted a stack without its companion Dockerfile")
	}
}

func TestDetectRuntimeDistinguishesComposeAndStack(t *testing.T) {
	cases := []struct {
		files   []string
		runtime string
	}{
		{[]string{"oppsai-stack.json", "compose.yaml", "Dockerfile"}, "stack"},
		{[]string{"compose.yaml", "Dockerfile"}, "compose"},
		{[]string{"docker-compose.yml"}, "compose"},
		{[]string{"Dockerfile", "package.json"}, "docker"},
		{[]string{"index.html"}, "static"},
	}
	for _, tc := range cases {
		dir := t.TempDir()
		for _, name := range tc.files {
			if err := os.WriteFile(filepath.Join(dir, name), []byte("ok\n"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		root, err := os.OpenRoot(dir)
		if err != nil {
			t.Fatal(err)
		}
		got := detectRuntime(root)
		_ = root.Close()
		if got != tc.runtime {
			t.Errorf("files %v: got runtime %q, want %q", tc.files, got, tc.runtime)
		}
	}
}
