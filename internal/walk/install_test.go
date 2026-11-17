package walk

import (
	"context"
	"testing"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
)

func TestInstallDifferentHeadSHA(t *testing.T) {
	ctx := context.Background()
	store := engine.NewMemoryStore()
	svc := engine.NewSessionService(store, nil)
	snap := review.SnapshotRef{RepoID: "repo", BaseSHA: "aaa", HeadSHA: "bbb"}
	sess, err := svc.CreateSession(ctx, engine.CreateSessionCommand{CommandID: "create-head-snap", Snapshot: snap})
	if err != nil {
		t.Fatal(err)
	}
	g := BaseGraph(snap, []Indexed{{Path: "A.java", After: &SideText{Hash: "h"}}})
	if err := Install(ctx, svc, sess.ID, g); err != nil {
		t.Fatal(err)
	}
	nextSnap := snap
	nextSnap.HeadSHA = "ccc"
	next := BaseGraph(nextSnap, []Indexed{{Path: "A.java", After: &SideText{Hash: "h"}}})
	if err := Install(ctx, svc, sess.ID, next); err != nil {
		t.Fatal(err)
	}
}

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

func TestInstallHeadChangeStalesDecision(t *testing.T) {
	ctx := context.Background()
	store := engine.NewMemoryStore()
	svc := engine.NewSessionService(store, nil)
	snap := review.SnapshotRef{RepoID: "repo", BaseSHA: "aaa", HeadSHA: "bbb"}
	sess, err := svc.CreateSession(ctx, engine.CreateSessionCommand{CommandID: "create-head", Snapshot: snap})
	if err != nil {
		t.Fatal(err)
	}
	g := BaseGraph(snap, []Indexed{{Path: "A.java", After: &SideText{Hash: "h"}}})
	g.Nodes = append(g.Nodes, review.Node{
		ID: "ev1", Type: review.NodeTypeEvidence, Subtype: string(review.OutcomePassed),
		Title:      "A.java",
		SourceRefs: []review.SourceRef{{Snapshot: snap, Side: review.SideHead, Path: "A.java", ContentHash: "h"}},
		Provenance: g.Nodes[0].Provenance,
	})
	g.Edges = append(g.Edges, review.Edge{
		ID: "edge-ch-ev1", FromID: "ch", Relation: "supports", ToID: "ev1", Provenance: g.Nodes[0].Provenance,
	})
	if err := Install(ctx, svc, sess.ID, g); err != nil {
		t.Fatal(err)
	}
	agg, err := store.Load(ctx, sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RecordDecision(ctx, engine.DecisionCommand{
		CommandID: "dec-head", SessionID: sess.ID, NodeID: "ch",
		Status: engine.DecisionHumanReview, ExpectedVersion: agg.Version, Snapshot: snap,
	}, engine.Actor{Kind: review.AuthorHuman, ID: "human"}); err != nil {
		t.Fatal(err)
	}
	nextSnap := snap
	nextSnap.HeadSHA = "ccc"
	next := BaseGraph(nextSnap, []Indexed{{Path: "A.java", After: &SideText{Hash: "h2"}}})
	if err := Install(ctx, svc, sess.ID, next); err != nil {
		t.Fatal(err)
	}
	after, err := store.Load(ctx, sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	kept, stale := countDecision(after.Decisions, "ch")
	if kept != 1 || stale != 1 {
		t.Fatalf("changed head decisions %+v", after.Decisions)
	}
	again := BaseGraph(nextSnap, []Indexed{{Path: "A.java", After: &SideText{Hash: "h3"}}})
	if err := Install(ctx, svc, sess.ID, again); err != nil {
		t.Fatal(err)
	}
	same, err := store.Load(ctx, sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	kept, stale = countDecision(same.Decisions, "ch")
	if kept != 1 || stale != 1 || len(same.Decisions) != len(after.Decisions) {
		t.Fatalf("same SHA decisions %+v", same.Decisions)
	}
}

func countDecision(decisions []engine.DecisionRecord, id review.NodeID) (kept, stale int) {
	for _, d := range decisions {
		if d.NodeID != id {
			continue
		}
		switch d.Status {
		case engine.DecisionHumanReview:
			kept++
		case engine.DecisionStale:
			stale++
		}
	}
	return kept, stale
}
