package walk

import (
	"context"
	"testing"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
)

func TestInstallKeepsDecision(t *testing.T) {
	ctx := context.Background()
	store := engine.NewMemoryStore()
	svc := engine.NewSessionService(store, nil)
	snap := review.SnapshotRef{RepoID: "repo", BaseSHA: "aaa", HeadSHA: "bbb"}
	sess, err := svc.CreateSession(ctx, engine.CreateSessionCommand{CommandID: "create-walk", Snapshot: snap})
	if err != nil {
		t.Fatal(err)
	}
	g := BaseGraph(snap, []Indexed{{Path: "A.java", After: &SideText{Hash: "h"}}})
	if err := Install(ctx, svc, sess.ID, g); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RecordDecision(ctx, engine.DecisionCommand{
		CommandID: "dec-1", SessionID: sess.ID, NodeID: "ch",
		Status: engine.DecisionHumanReview, ExpectedVersion: 2, Snapshot: snap,
	}, engine.Actor{Kind: review.AuthorHuman, ID: "human"}); err != nil {
		t.Fatal(err)
	}
	next := BaseGraph(snap, []Indexed{{Path: "A.java", After: &SideText{Hash: "h2"}}})
	if err := Install(ctx, svc, sess.ID, next); err != nil {
		t.Fatal(err)
	}
	agg, err := store.Load(ctx, sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(agg.Decisions) != 1 || agg.Decisions[0].Status != engine.DecisionHumanReview {
		t.Fatalf("decisions %+v", agg.Decisions)
	}
	if agg.Graph.Nodes[1].After.ContentHash != "h2" {
		t.Fatalf("graph %+v", agg.Graph.Nodes[1])
	}
}