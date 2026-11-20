//go:build cgo

package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestIndexRepoJavaFile(t *testing.T) {
	repo := t.TempDir()
	gitCmd(t, repo, "init")
	javaPath := filepath.Join(repo, "src", "Sample.java")
	if err := os.MkdirAll(filepath.Dir(javaPath), 0o755); err != nil {
		t.Fatal(err)
	}
	body := "package sample;\npublic class Sample {\n  public void run() {}\n}\n"
	if err := os.WriteFile(javaPath, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	gitCmd(t, repo, "add", ".")
	gitCmd(t, repo, "commit", "-m", "add sample")

	root, err := indexRepo(context.Background(), repo, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if root.Files == 0 || root.Symbols == 0 {
		t.Fatalf("root commit report = %+v", root)
	}
	if root.Base == "" || root.Head == "" || root.Base != root.Head {
		t.Fatalf("root commit revisions = %+v", root)
	}

	if err := os.WriteFile(javaPath, []byte(body+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitCmd(t, repo, "add", ".")
	gitCmd(t, repo, "commit", "-m", "edit sample")
	changed, err := indexRepo(context.Background(), repo, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if changed.Files == 0 || changed.Symbols == 0 {
		t.Fatalf("changed report = %+v", changed)
	}
	if changed.Base == "" || changed.Head == "" || changed.Base == changed.Head {
		t.Fatalf("changed revisions = %+v", changed)
	}
	if !containsPath(changed.Committed, "src/Sample.java") || !containsPath(changed.Indexed, "src/Sample.java") {
		t.Fatalf("changed paths = %+v", changed)
	}

	if err := os.WriteFile(filepath.Join(repo, "notes.txt"), []byte("local\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dirty, err := indexRepo(context.Background(), repo, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !containsPath(dirty.Dirty, "notes.txt") {
		t.Fatalf("dirty paths = %+v", dirty)
	}
	if dirty.Note != "" {
		t.Fatalf("java change should stay indexed, note = %q", dirty.Note)
	}
}

func containsPath(paths []string, want string) bool {
	for _, path := range paths {
		if path == want {
			return true
		}
	}
	return false
}

func gitCmd(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=test",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}
