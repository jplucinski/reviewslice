//go:build cgo

package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jedrz/changegraph/internal/adapters/sqlite"
	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/walk"
)

func TestAuthorReviewInstallsGraph(t *testing.T) {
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
	if err := os.WriteFile(javaPath, []byte(body+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitCmd(t, repo, "add", ".")
	gitCmd(t, repo, "commit", "-m", "edit sample")

	ctx := context.Background()
	state := t.TempDir()
	store, err := sqlite.Open(ctx, filepath.Join(state, sessionsDBName))
	if err != nil {
		t.Fatal(err)
	}
	sess, err := engine.NewSessionService(store, nil).CreateSession(ctx, engine.CreateSessionCommand{
		CommandID: "create-author",
		Snapshot:  review.SnapshotRef{RepoID: review.RepoID(repo), BaseSHA: "base", HeadSHA: "head"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]any{"sessionId": sess.ID, "version": sess.Version, "repo": repo})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, cliSessionFile), raw, 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := authorReview(ctx, repo, state, string(sess.ID), "", "", "unconfigured", offlineModel{}, walk.AnnotationTokens(256, false))
	if err != nil {
		t.Fatal(err)
	}
	if got.Files != 1 || got.Annotation == "" || got.Base == "" || got.Head == "" {
		t.Fatalf("result %+v", got)
	}
	if !strings.HasPrefix(got.Annotation, "unconfigured") {
		t.Fatalf("annotation %q", got.Annotation)
	}
	store, err = sqlite.Open(ctx, filepath.Join(state, sessionsDBName))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	agg, err := store.Load(ctx, sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	var question int
	for _, n := range agg.Graph.Nodes {
		if n.Type == review.NodeTypeArchitecture {
			t.Fatal("architecture node")
		}
		if n.ID == "q-annotation" {
			question++
		}
		if n.ID == "f1" && (n.Before == nil || n.After == nil) {
			t.Fatal("sample file lost a side")
		}
	}
	if question != 1 {
		t.Fatalf("annotation nodes %d result %+v", question, got)
	}
	if agg.State != engine.SessionReviewable {
		t.Fatalf("stored state %s nodes %d", agg.State, len(agg.Graph.Nodes))
	}
}

func TestAuthorReviewNoJava(t *testing.T) {
	repo := t.TempDir()
	gitCmd(t, repo, "init")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("# hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitCmd(t, repo, "add", ".")
	gitCmd(t, repo, "commit", "-m", "readme")

	ctx := context.Background()
	state := t.TempDir()
	store, err := sqlite.Open(ctx, filepath.Join(state, sessionsDBName))
	if err != nil {
		t.Fatal(err)
	}
	sess, err := engine.NewSessionService(store, nil).CreateSession(ctx, engine.CreateSessionCommand{
		CommandID: "create-no-java",
		Snapshot:  review.SnapshotRef{RepoID: review.RepoID(repo), BaseSHA: "base", HeadSHA: "head"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]any{"sessionId": sess.ID, "version": sess.Version, "repo": repo})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, cliSessionFile), raw, 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := authorReview(ctx, repo, state, string(sess.ID), "", "", "unconfigured", offlineModel{}, walk.AnnotationTokens(256, false))
	if err != nil {
		t.Fatal(err)
	}
	if got.Files != 0 || got.Annotation != "ok" {
		t.Fatalf("result %+v", got)
	}
	store, err = sqlite.Open(ctx, filepath.Join(state, sessionsDBName))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	agg, err := store.Load(ctx, sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(agg.Graph.Nodes) != 1 || agg.Graph.Nodes[0].Type != review.NodeTypeChange {
		t.Fatalf("graph nodes %+v", agg.Graph.Nodes)
	}
	for _, n := range agg.Graph.Nodes {
		if n.ID == "q-annotation" {
			t.Fatal("q-annotation on empty index")
		}
	}
}