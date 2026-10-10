package git_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
	"github.com/jedrz/changegraph/internal/source/git"
)

func TestPaths(t *testing.T) {
	t.Run("unicode path collect and read", func(t *testing.T) {
		repo := newRepo(t)
		name := "src/日本語/App.java"
		commitFile(t, repo, name, "unicode body", "unicode")
		gitCmd(t, repo, "checkout", "-b", "feature")
		writeFile(t, repo, name, "unicode head")
		gitCmd(t, repo, "add", "--", name)
		gitCmd(t, repo, "commit", "-m", "unicode head")

		got, err := git.Collect(context.Background(), repo, git.RevisionRange{Base: "main", Head: "feature"}, git.CollectOptions{})
		if err != nil {
			t.Fatalf("Collect: %v", err)
		}
		if !slices.Contains(changePaths(got), name) {
			t.Fatalf("changes %v missing %s", changePaths(got), name)
		}
		r, err := git.Open(repo, got)
		if err != nil {
			t.Fatal(err)
		}
		body, err := r.Read(context.Background(), review.SideHead, name)
		if err != nil {
			t.Fatal(err)
		}
		if string(body) != "unicode head" {
			t.Fatalf("HEAD = %q", body)
		}
		if err := git.ValidatePath(repo, name); err != nil {
			t.Fatalf("ValidatePath: %v", err)
		}
	})

	t.Run("CRLF bytes preserved", func(t *testing.T) {
		repo := newRepo(t)
		body := "line1\r\nline2\r\n"
		commitFile(t, repo, "crlf.txt", body, "crlf")
		got, err := git.Collect(context.Background(), repo, git.RevisionRange{Base: "main", Head: "main"}, git.CollectOptions{})
		if err != nil {
			t.Fatalf("Collect: %v", err)
		}
		r, err := git.Open(repo, got)
		if err != nil {
			t.Fatal(err)
		}
		read, err := r.Read(context.Background(), review.SideHead, "crlf.txt")
		if err != nil {
			t.Fatal(err)
		}
		if string(read) != body {
			t.Fatalf("bytes = %q want %q", read, body)
		}
	})

	t.Run("binary read", func(t *testing.T) {
		repo := newRepo(t)
		body := []byte{0x00, 0xff, 0x89, 0x50, 0x4e, 0x47}
		writeFileBytes(t, repo, "bin.dat", body)
		gitCmd(t, repo, "add", "--", "bin.dat")
		gitCmd(t, repo, "commit", "-m", "binary")

		got, err := git.Collect(context.Background(), repo, git.RevisionRange{Base: "main", Head: "main"}, git.CollectOptions{})
		if err != nil {
			t.Fatalf("Collect: %v", err)
		}
		r, err := git.Open(repo, got)
		if err != nil {
			t.Fatal(err)
		}
		read, err := r.Read(context.Background(), review.SideHead, "bin.dat")
		if err != nil {
			t.Fatal(err)
		}
		if string(read) != string(body) {
			t.Fatalf("binary mismatch")
		}
	})

	t.Run("rename and delete in change set", func(t *testing.T) {
		repo := newRepo(t)
		commitFile(t, repo, "old/name.txt", "payload", "base")
		commitFile(t, repo, "gone.txt", "gone", "add gone on main")
		gitCmd(t, repo, "checkout", "-b", "feature")
		oldFull := filepath.Join(repo, filepath.FromSlash("old/name.txt"))
		newFull := filepath.Join(repo, filepath.FromSlash("new/name.txt"))
		if err := os.MkdirAll(filepath.Dir(newFull), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(oldFull, newFull); err != nil {
			t.Fatal(err)
		}
		gitCmd(t, repo, "add", "-A")
		gitCmd(t, repo, "commit", "-m", "rename")
		if err := os.Remove(filepath.Join(repo, "gone.txt")); err != nil {
			t.Fatal(err)
		}
		gitCmd(t, repo, "add", "--", "gone.txt")
		gitCmd(t, repo, "commit", "-m", "delete gone")

		got, err := git.Collect(context.Background(), repo, git.RevisionRange{Base: "main", Head: "feature"}, git.CollectOptions{})
		if err != nil {
			t.Fatalf("Collect: %v", err)
		}
		paths := changePaths(got)
		for _, path := range []string{"old/name.txt", "new/name.txt", "gone.txt"} {
			if !slices.Contains(paths, path) {
				t.Fatalf("changes %v missing %s", paths, path)
			}
		}
		byPath := map[string]source.Change{}
		for _, c := range got.Changes {
			byPath[c.Path] = c
		}
		if byPath["old/name.txt"].HeadHash != "" {
			t.Fatalf("rename source should lose head hash: %#v", byPath["old/name.txt"])
		}
		if byPath["new/name.txt"].BaseHash != "" {
			t.Fatalf("rename target should lack base hash: %#v", byPath["new/name.txt"])
		}
		if byPath["gone.txt"].HeadHash != "" || byPath["gone.txt"].BaseHash == "" {
			t.Fatalf("delete should keep base only: %#v", byPath["gone.txt"])
		}
	})

	t.Run("submodule unsupported explicitly", func(t *testing.T) {
		repo := newRepo(t)
		commitFile(t, repo, "README", "readme", "base")
		sub := filepath.Join(t.TempDir(), "nested")
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatal(err)
		}
		gitCmd(t, sub, "init", "-b", "main")
		gitCmd(t, sub, "config", "commit.gpgsign", "false")
		writeFile(t, sub, "inside.txt", "sub")
		gitCmd(t, sub, "add", "--", "inside.txt")
		gitCmd(t, sub, "commit", "-m", "sub init")
		gitCmd(t, repo, "submodule", "add", filepath.ToSlash(sub), "vendor/mod")
		gitCmd(t, repo, "commit", "-m", "add submodule")

		head := revParse(t, repo, "HEAD")
		om, skip, err := git.SubmoduleOmission(context.Background(), repo, head, "vendor/mod")
		if err != nil {
			t.Fatalf("SubmoduleOmission: %v", err)
		}
		if !skip || om.Reason != git.ErrSubmoduleUnsupported.Error() {
			t.Fatalf("omission = %#v skip=%v", om, skip)
		}
		got, err := git.Collect(context.Background(), repo, git.RevisionRange{Base: "HEAD~1", Head: "HEAD"}, git.CollectOptions{})
		if err != nil {
			t.Fatalf("Collect: %v", err)
		}
		for _, o := range got.Omissions {
			if o.Path == "vendor/mod" && o.Reason == git.ErrSubmoduleUnsupported.Error() {
				return
			}
		}
		t.Fatalf("Collect omissions %#v missing submodule", got.Omissions)
	})

	t.Run("symlink outside root is not read", func(t *testing.T) {
		repo := newRepo(t)
		commitFile(t, repo, "README", "readme", "base")
		parent := filepath.Dir(repo)
		target := filepath.Join(parent, "secret-outside.txt")
		if err := os.WriteFile(target, []byte("secret"), 0o644); err != nil {
			t.Fatal(err)
		}
		defer os.Remove(target)
		link := filepath.Join(repo, "escape")
		rel, err := filepath.Rel(filepath.Dir(link), target)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(rel, link); err != nil {
			if err := os.Symlink(target, link); err != nil {
				t.Skip("symlinks unavailable")
			}
		}
		if err := git.ValidatePath(repo, "escape"); err == nil {
			t.Fatal("expected ValidatePath to reject escaping symlink")
		}
		_, err = git.ReadWorktree(repo, "escape")
		if !errors.Is(err, git.ErrPathOutsideRoot) {
			t.Fatalf("ReadWorktree err = %v", err)
		}
	})

	t.Run("metacharacter filename does not use shell", func(t *testing.T) {
		repo := newRepo(t)
		name := `src/$(echo pwned).java`
		writeFile(t, repo, name, "safe")
		cmd := exec.Command("git", "-C", repo, "add", "--", name)
		cmd.Env = gitTestEnv(t)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git add: %v\n%s", err, out)
		}
		gitCmd(t, repo, "commit", "-m", "metachar")
		marker := filepath.Join(repo, "pwned")
		if _, err := os.Stat(marker); err == nil {
			t.Fatal("shell metacharacters were interpreted")
		}
		body, err := git.ReadWorktree(repo, name)
		if err != nil {
			t.Fatal(err)
		}
		if string(body) != "safe" {
			t.Fatalf("body = %q", body)
		}
	})

	t.Run("invalid paths rejected", func(t *testing.T) {
		repo := newRepo(t)
		abs := "/outside-only"
		if runtime.GOOS == "windows" {
			abs = "C:/outside-only"
		}
		for _, path := range []string{"", "../etc/passwd", abs, "a\x00b"} {
			if err := git.ValidatePath(repo, path); err == nil {
				t.Fatalf("ValidatePath(%q) expected error", path)
			}
		}
	})
}

func writeFileBytes(t *testing.T, repo, path string, body []byte) {
	t.Helper()
	full := filepath.Join(repo, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, body, 0o644); err != nil {
		t.Fatal(err)
	}
}
