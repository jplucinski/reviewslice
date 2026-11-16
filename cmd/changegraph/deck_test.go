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

func TestLoadDeck(t *testing.T) {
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
		CommandID: "create-deck",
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

	_, err = authorReview(ctx, repo, state, string(sess.ID), "", "", offlineModel{}, walk.AnnotationTokens(256, false))
	if err != nil {
		t.Fatal(err)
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
	blobs, err := loadDeck(ctx, repo, agg.Graph)
	if err != nil {
		t.Fatal(err)
	}
	var fileID string
	for _, n := range agg.Graph.Nodes {
		if n.Type == review.NodeTypeBehavior && n.Before != nil && n.After != nil && n.Before.Path == filepath.ToSlash("src/Sample.java") {
			fileID = string(n.ID)
			break
		}
	}
	if fileID == "" {
		t.Fatal("sample behavior node missing")
	}
	blob, ok := blobs[fileID]
	if !ok || blob.Err != "" {
		t.Fatalf("blob %+v ok %v", blob, ok)
	}
	if !strings.Contains(blob.Before, "run()") || !strings.Contains(blob.After, "run()") {
		t.Fatalf("sides %q %q", blob.Before, blob.After)
	}

	bad := agg.Graph
	for i := range bad.Nodes {
		n := &bad.Nodes[i]
		if n.ID == review.NodeID(fileID) && n.Before != nil {
			ref := *n.Before
			ref.ContentHash = "bad"
			n.Before = &ref
			break
		}
	}
	blobs, err = loadDeck(ctx, repo, bad)
	if err != nil {
		t.Fatal(err)
	}
	blob = blobs[fileID]
	if blob.Before != "" || !strings.Contains(blob.Err, "hash mismatch") {
		t.Fatalf("tampered %+v", blob)
	}
}