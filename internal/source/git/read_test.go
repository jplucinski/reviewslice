package git_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
	"github.com/jedrz/changegraph/internal/source/git"
)

func testReaderSubtests(t *testing.T) {
	t.Helper()
	t.Run("immutable read is separate from changed entries", func(t *testing.T) {
		repo := newRepo(t)
		commitFile(t, repo, "README", "readme", "base")
		commitFile(t, repo, "src/App.java", "base", "app base")
		gitCmd(t, repo, "checkout", "-b", "feature")
		commitFile(t, repo, "src/App.java", "head", "app head")
		commitFile(t, repo, "src/AppTest.java", "test", "test")
		before := worktreeMark(t, repo)

		got, err := git.Collect(context.Background(), repo, git.RevisionRange{Base: "main", Head: "feature"}, git.CollectOptions{})
		if err != nil {
			t.Fatalf("Collect: %v", err)
		}
		r, err := git.Open(repo, got)
		if err != nil {
			t.Fatal(err)
		}
		base, err := r.Read(context.Background(), review.SideBase, "src/App.java")
		if err != nil {
			t.Fatal(err)
		}
		if string(base) != "base" {
			t.Fatalf("BASE = %q", base)
		}
		head, err := r.Read(context.Background(), review.SideHead, "src/App.java")
		if err != nil {
			t.Fatal(err)
		}
		if string(head) != "head" {
			t.Fatalf("HEAD = %q", head)
		}
		baseNames, err := r.Enumerate(context.Background(), review.SideBase)
		if err != nil {
			t.Fatal(err)
		}
		headNames, err := r.Enumerate(context.Background(), review.SideHead)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(baseNames, "README") || slices.Contains(baseNames, "src/AppTest.java") {
			t.Fatalf("BASE enumerate = %v", baseNames)
		}
		if !slices.Contains(headNames, "README") || !slices.Contains(headNames, "src/AppTest.java") {
			t.Fatalf("HEAD enumerate = %v", headNames)
		}
		if slices.Contains(changePaths(got), "README") {
			t.Fatalf("enumerate path leaked into changes: %#v", got.Changes)
		}
		if _, err := r.Read(context.Background(), review.SideHead, "missing.txt"); !errors.Is(err, source.ErrNotFound) {
			t.Fatalf("missing read err = %v", err)
		}
		if worktreeMark(t, repo) != before {
			t.Fatalf("read checked out the repo: before %q after %q", before, worktreeMark(t, repo))
		}
	})

	t.Run("dirty read follows the manifest", func(t *testing.T) {
		repo := featureRepo(t)
		writeFile(t, repo, "src/App.java", "dirty")
		got, err := git.Collect(context.Background(), repo, git.RevisionRange{Base: "main", Head: "feature"}, git.CollectOptions{})
		if err != nil {
			t.Fatalf("Collect: %v", err)
		}
		r, err := git.Open(repo, got)
		if err != nil {
			t.Fatal(err)
		}
		body, err := r.Read(context.Background(), review.SideHead, "src/App.java")
		if err != nil {
			t.Fatal(err)
		}
		if string(body) != "dirty" {
			t.Fatalf("dirty HEAD = %q", body)
		}
		base, err := r.Read(context.Background(), review.SideBase, "src/App.java")
		if err != nil {
			t.Fatal(err)
		}
		if string(base) != "base" {
			t.Fatalf("dirty snapshot still changed BASE = %q", base)
		}
		names, err := r.Enumerate(context.Background(), review.SideHead)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(names, "src/App.java") {
			t.Fatalf("enumerate = %v", names)
		}
	})
}
