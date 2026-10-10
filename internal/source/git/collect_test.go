package git_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
	"github.com/jedrz/changegraph/internal/source/git"
)

func TestCollect(t *testing.T) {
	t.Run("refs become SHAs and keep tests and dependencies", func(t *testing.T) {
		repo := newRepo(t)
		commitFile(t, repo, "README", "readme", "base")
		commitFile(t, repo, "src/App.java", "base", "app base")
		gitCmd(t, repo, "checkout", "-b", "feature")
		commitFile(t, repo, "src/App.java", "head", "app head")
		commitFile(t, repo, "src/AppTest.java", "test", "test")
		commitFile(t, repo, "pom.xml", "<project></project>", "deps")

		base := revParse(t, repo, "main")
		head := revParse(t, repo, "feature")
		before := worktreeMark(t, repo)

		got, err := git.Collect(context.Background(), repo, git.RevisionRange{Base: "main", Head: "feature"}, git.CollectOptions{})
		if err != nil {
			t.Fatalf("Collect: %v", err)
		}
		if got.Snapshot.BaseSHA != base || got.Snapshot.HeadSHA != head {
			t.Fatalf("SHAs = %s %s, want %s %s", got.Snapshot.BaseSHA, got.Snapshot.HeadSHA, base, head)
		}
		if got.Snapshot.BaseSHA == "main" || got.Snapshot.HeadSHA == "feature" {
			t.Fatalf("snapshot kept ref names: %#v", got.Snapshot)
		}
		abs, err := filepath.Abs(repo)
		if err != nil {
			t.Fatal(err)
		}
		if string(got.Snapshot.RepoID) != abs {
			t.Fatalf("repoId = %q, want %q", got.Snapshot.RepoID, abs)
		}
		if got.Snapshot.DirtyContentHash != "" || len(got.DirtyManifest) != 0 {
			t.Fatalf("clean tree recorded dirty %#v %q", got.DirtyManifest, got.Snapshot.DirtyContentHash)
		}
		if got.Completeness != source.CompletenessComplete || len(got.Omissions) != 0 {
			t.Fatalf("completeness=%q omissions=%#v", got.Completeness, got.Omissions)
		}
		paths := changePaths(got)
		for _, path := range []string{"src/App.java", "src/AppTest.java", "pom.xml"} {
			if !slices.Contains(paths, path) {
				t.Fatalf("changes %v missing %s", paths, path)
			}
		}
		if slices.Contains(paths, "README") {
			t.Fatalf("unchanged README listed in changes: %v", paths)
		}
		if worktreeMark(t, repo) != before {
			t.Fatalf("collect changed the worktree: before %q after %q", before, worktreeMark(t, repo))
		}
	})

	t.Run("dirty worktree has a manifest hash", func(t *testing.T) {
		repo := featureRepo(t)
		writeFile(t, repo, "src/App.java", "dirty")
		writeFile(t, repo, "notes.txt", "note")
		if err := os.Remove(filepath.Join(repo, "README")); err != nil {
			t.Fatal(err)
		}

		got, err := git.Collect(context.Background(), repo, git.RevisionRange{Base: "main", Head: "feature"}, git.CollectOptions{})
		if err != nil {
			t.Fatalf("Collect: %v", err)
		}
		if got.Snapshot.DirtyContentHash == "" {
			t.Fatal("missing dirty hash")
		}
		manifest := map[string]source.DirtyFile{}
		for _, f := range got.DirtyManifest {
			manifest[f.Path] = f
		}
		app, ok := manifest["src/App.java"]
		if !ok || app.Deleted || app.ContentHash != hashBytes([]byte("dirty")) {
			t.Fatalf("App.java manifest = %#v", app)
		}
		note, ok := manifest["notes.txt"]
		if !ok || note.Deleted || note.ContentHash != hashBytes([]byte("note")) {
			t.Fatalf("notes.txt manifest = %#v", note)
		}
		readme, ok := manifest["README"]
		if !ok || !readme.Deleted || readme.ContentHash != "" {
			t.Fatalf("README manifest = %#v", readme)
		}
		if got.Snapshot.DirtyContentHash != manifestHash(got.DirtyManifest) {
			t.Fatalf("dirty hash = %q, want %q", got.Snapshot.DirtyContentHash, manifestHash(got.DirtyManifest))
		}
		if slices.Contains(changePaths(got), "notes.txt") {
			t.Fatalf("untracked file listed as a commit change: %#v", got.Changes)
		}

		writeFile(t, repo, "src/App.java", "dirtier")
		r, err := git.Open(repo, got)
		if err != nil {
			t.Fatal(err)
		}
		_, err = r.Read(context.Background(), review.SideHead, "src/App.java")
		if !errors.Is(err, source.ErrHashMismatch) {
			t.Fatalf("stale dirty read err = %v", err)
		}
		if got.Snapshot.DirtyContentHash != manifestHash(got.DirtyManifest) {
			t.Fatal("session dirty hash changed after a later edit")
		}
	})

	t.Run("branch move does not change the collected session", func(t *testing.T) {
		repo := featureRepo(t)
		got, err := git.Collect(context.Background(), repo, git.RevisionRange{Base: "main", Head: "feature"}, git.CollectOptions{})
		if err != nil {
			t.Fatalf("Collect: %v", err)
		}
		head := got.Snapshot.HeadSHA
		r, err := git.Open(repo, got)
		if err != nil {
			t.Fatal(err)
		}
		commitFile(t, repo, "src/Later.java", "later", "move branch")

		if got.Snapshot.HeadSHA != head {
			t.Fatalf("session head changed to %s", got.Snapshot.HeadSHA)
		}
		body, err := r.Read(context.Background(), review.SideHead, "src/App.java")
		if err != nil {
			t.Fatal(err)
		}
		if string(body) != "head" {
			t.Fatalf("read after branch move = %q", body)
		}
		names, err := r.Enumerate(context.Background(), review.SideHead)
		if err != nil {
			t.Fatal(err)
		}
		if slices.Contains(names, "src/Later.java") {
			t.Fatalf("enumerate followed the branch: %v", names)
		}
	})

	t.Run("unknown ref", func(t *testing.T) {
		repo := featureRepo(t)
		_, err := git.Collect(context.Background(), repo, git.RevisionRange{Base: "main", Head: "no-such-ref"}, git.CollectOptions{})
		if !errors.Is(err, git.ErrUnknownRef) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("not a repository", func(t *testing.T) {
		_, err := git.Collect(context.Background(), t.TempDir(), git.RevisionRange{Base: "main", Head: "feature"}, git.CollectOptions{})
		if !errors.Is(err, git.ErrNotRepository) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("cancelled", func(t *testing.T) {
		repo := featureRepo(t)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := git.Collect(ctx, repo, git.RevisionRange{Base: "main", Head: "feature"}, git.CollectOptions{})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v", err)
		}
	})

	testReaderSubtests(t)
}

func featureRepo(t *testing.T) string {
	t.Helper()
	repo := newRepo(t)
	commitFile(t, repo, "README", "readme", "base")
	commitFile(t, repo, "src/App.java", "base", "app base")
	gitCmd(t, repo, "checkout", "-b", "feature")
	commitFile(t, repo, "src/App.java", "head", "app head")
	return repo
}

func newRepo(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	gitCmd(t, repo, "init", "-b", "main")
	gitCmd(t, repo, "config", "core.autocrlf", "false")
	gitCmd(t, repo, "config", "commit.gpgsign", "false")
	return repo
}

func commitFile(t *testing.T, repo, path, body, message string) {
	t.Helper()
	writeFile(t, repo, path, body)
	gitCmd(t, repo, "add", "--", path)
	gitCmd(t, repo, "commit", "-m", message)
}

func writeFile(t *testing.T, repo, path, body string) {
	t.Helper()
	full := filepath.Join(repo, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func gitCmd(t *testing.T, repo string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
	cmd.Env = gitTestEnv(t)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

func revParse(t *testing.T, repo, rev string) string {
	t.Helper()
	cmd := exec.Command("git", "-C", repo, "rev-parse", "--verify", rev+"^{commit}")
	cmd.Env = gitTestEnv(t)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("rev-parse %s: %v", rev, err)
	}
	return strings.TrimSpace(string(out))
}

func worktreeMark(t *testing.T, repo string) string {
	t.Helper()
	head := revParse(t, repo, "HEAD")
	cmd := exec.Command("git", "-C", repo, "branch", "--show-current")
	cmd.Env = gitTestEnv(t)
	branch, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(filepath.Join(repo, "src", "App.java"))
	if err != nil {
		t.Fatal(err)
	}
	return head + "|" + strings.TrimSpace(string(branch)) + "|" + string(body)
}

func gitTestEnv(t *testing.T) []string {
	t.Helper()
	cfg := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(cfg, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	return append(os.Environ(),
		"GIT_CONFIG_GLOBAL="+cfg,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
}

func changePaths(set source.ChangeSet) []string {
	paths := make([]string, len(set.Changes))
	for i, c := range set.Changes {
		paths[i] = c.Path
	}
	return paths
}

func hashBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func manifestHash(files []source.DirtyFile) string {
	sorted := append([]source.DirtyFile(nil), files...)
	slices.SortFunc(sorted, func(a, b source.DirtyFile) int {
		return strings.Compare(a.Path, b.Path)
	})
	var buf bytes.Buffer
	for _, f := range sorted {
		del := "0"
		if f.Deleted {
			del = "1"
		}
		buf.WriteString(f.Path)
		buf.WriteByte(0)
		buf.WriteString(f.ContentHash)
		buf.WriteByte(0)
		buf.WriteString(del)
		buf.WriteByte('\n')
	}
	return hashBytes(buf.Bytes())
}
