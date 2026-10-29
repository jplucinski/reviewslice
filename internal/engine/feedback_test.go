package engine_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
)

func TestFeedback(t *testing.T) {
	ctx := context.Background()
	snap := review.SnapshotRef{RepoID: "repo", BaseSHA: "base", HeadSHA: "head-sha"}
	human := engine.Actor{Kind: review.AuthorHuman, ID: "alice"}
	agent := engine.Actor{Kind: review.AuthorAgent, ID: "agent-1"}

	openWithClaim := func(t *testing.T, commandID string) (*engine.Service, engine.SessionID, review.NodeID) {
		t.Helper()
		store := engine.NewMemoryStore()
		svc := engine.NewSessionService(store, nil)
		sess, err := svc.CreateSession(ctx, engine.CreateSessionCommand{
			CommandID: commandID,
			Snapshot:  snap,
		})
		if err != nil {
			t.Fatal(err)
		}
		claimID := review.NodeID("claim-behavior")
		agg, err := store.Load(ctx, sess.ID)
		if err != nil {
			t.Fatal(err)
		}
		agg.Graph.Nodes = []review.Node{{
			ID:    claimID,
			Type:  review.NodeTypeBehavior,
			Title: "Handles retries",
		}}
		_, err = store.Commit(ctx, engine.Mutation{
			Session:         agg,
			ExpectedVersion: 1,
			CommandID:       "seed-graph",
			PayloadHash:     "seed",
			Result:          engine.CommandResult{CommandID: "seed-graph", Version: 2},
		})
		if err != nil {
			t.Fatal(err)
		}
		return svc, sess.ID, claimID
	}

	t.Run("correct_records_author_and_snapshot_sha", func(t *testing.T) {
		store := engine.NewMemoryStore()
		svc := engine.NewSessionService(store, nil)
		sess, err := svc.CreateSession(ctx, engine.CreateSessionCommand{CommandID: "create-fb", Snapshot: snap})
		if err != nil {
			t.Fatal(err)
		}
		claim := review.NodeID("claim-1")
		agg, _ := store.Load(ctx, sess.ID)
		agg.Graph.Nodes = []review.Node{{ID: claim, Type: review.NodeTypeBehavior, Title: "x"}}
		if _, err := store.Commit(ctx, engine.Mutation{
			Session: agg, ExpectedVersion: 1, CommandID: "seed", PayloadHash: "seed",
			Result: engine.CommandResult{CommandID: "seed", Version: 2},
		}); err != nil {
			t.Fatal(err)
		}
		got, err := svc.RecordFeedback(ctx, engine.FeedbackCommand{
			CommandID: "fb-c", SessionID: sess.ID, TargetID: claim,
			Verdict: engine.FeedbackCorrect, Comment: "ok", ExpectedVersion: 2, Snapshot: snap,
		}, human)
		if err != nil {
			t.Fatal(err)
		}
		if got.Version != 3 {
			t.Fatalf("result = %+v", got)
		}
		loaded, err := store.Load(ctx, sess.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(loaded.Feedback) != 1 {
			t.Fatalf("feedback = %+v", loaded.Feedback)
		}
		rec := loaded.Feedback[0]
		if rec.Verdict != engine.FeedbackCorrect || rec.Actor != human || rec.Snapshot.HeadSHA != "head-sha" {
			t.Fatalf("record = %+v", rec)
		}
	})

	t.Run("incorrect_keeps_original_claim_and_adds_correction", func(t *testing.T) {
		store := engine.NewMemoryStore()
		svc := engine.NewSessionService(store, nil)
		sess, err := svc.CreateSession(ctx, engine.CreateSessionCommand{CommandID: "create-inc", Snapshot: snap})
		if err != nil {
			t.Fatal(err)
		}
		claim := review.NodeID("claim-2")
		agg, _ := store.Load(ctx, sess.ID)
		agg.Graph.Nodes = []review.Node{{ID: claim, Type: review.NodeTypeInvariant, Title: "old claim"}}
		if _, err := store.Commit(ctx, engine.Mutation{
			Session: agg, ExpectedVersion: 1, CommandID: "seed2", PayloadHash: "seed2",
			Result: engine.CommandResult{CommandID: "seed2", Version: 2},
		}); err != nil {
			t.Fatal(err)
		}
		got, err := svc.RecordFeedback(ctx, engine.FeedbackCommand{
			CommandID: "fb-inc", SessionID: sess.ID, TargetID: claim,
			Verdict: engine.FeedbackIncorrect, Comment: "not true", ExpectedVersion: 2, Snapshot: snap,
		}, human)
		if err != nil {
			t.Fatal(err)
		}
		if !got.ReanalysisRequested || len(got.ReanalysisTargets) != 1 || got.ReanalysisTargets[0] != claim {
			t.Fatalf("result = %+v", got)
		}
		loaded, _ := store.Load(ctx, sess.ID)
		if len(loaded.Graph.Nodes) != 2 {
			t.Fatalf("nodes = %+v", loaded.Graph.Nodes)
		}
		if loaded.Graph.Nodes[0].ID != claim || loaded.Graph.Nodes[0].Title != "old claim" {
			t.Fatalf("original = %+v", loaded.Graph.Nodes[0])
		}
		if loaded.Feedback[0].CorrectionNodeID == "" {
			t.Fatalf("feedback = %+v", loaded.Feedback[0])
		}
		hasContradicts := false
		for _, e := range loaded.Graph.Edges {
			if e.Relation == "contradicts" && e.FromID == claim {
				hasContradicts = true
			}
		}
		if !hasContradicts {
			t.Fatal("missing contradicts edge")
		}
	})

	t.Run("missing_requests_reanalysis", func(t *testing.T) {
		store := engine.NewMemoryStore()
		svc := engine.NewSessionService(store, nil)
		sess, err := svc.CreateSession(ctx, engine.CreateSessionCommand{CommandID: "create-miss", Snapshot: snap})
		if err != nil {
			t.Fatal(err)
		}
		claim := review.NodeID("claim-3")
		agg, _ := store.Load(ctx, sess.ID)
		agg.Graph.Nodes = []review.Node{{ID: claim, Type: review.NodeTypeQuestion, Title: "gap"}}
		if _, err := store.Commit(ctx, engine.Mutation{
			Session: agg, ExpectedVersion: 1, CommandID: "seed3", PayloadHash: "seed3",
			Result: engine.CommandResult{CommandID: "seed3", Version: 2},
		}); err != nil {
			t.Fatal(err)
		}
		got, err := svc.RecordFeedback(ctx, engine.FeedbackCommand{
			CommandID: "fb-miss", SessionID: sess.ID, TargetID: claim,
			Verdict: engine.FeedbackMissing, Comment: "need analysis", ExpectedVersion: 2, Snapshot: snap,
		}, human)
		if err != nil {
			t.Fatal(err)
		}
		if !got.ReanalysisRequested {
			t.Fatalf("result = %+v", got)
		}
	})

	t.Run("not_training_upload_stays_in_session_aggregate", func(t *testing.T) {
		store := engine.NewMemoryStore()
		svc := engine.NewSessionService(store, nil)
		sess, _ := svc.CreateSession(ctx, engine.CreateSessionCommand{CommandID: "create-local", Snapshot: snap})
		claim := review.NodeID("claim-4")
		agg, _ := store.Load(ctx, sess.ID)
		agg.Graph.Nodes = []review.Node{{ID: claim, Type: review.NodeTypeBehavior, Title: "y"}}
		_, _ = store.Commit(ctx, engine.Mutation{
			Session: agg, ExpectedVersion: 1, CommandID: "seed4", PayloadHash: "seed4",
			Result: engine.CommandResult{CommandID: "seed4", Version: 2},
		})
		_, err := svc.RecordFeedback(ctx, engine.FeedbackCommand{
			CommandID: "fb-local", SessionID: sess.ID, TargetID: claim,
			Verdict: engine.FeedbackCorrect, ExpectedVersion: 2, Snapshot: snap,
		}, human)
		if err != nil {
			t.Fatal(err)
		}
		loaded, _ := store.Load(ctx, sess.ID)
		if len(loaded.Feedback) != 1 {
			t.Fatal("expected session-local feedback log")
		}
	})

	t.Run("agent_cannot_record_feedback", func(t *testing.T) {
		svc, id, claim := openWithClaim(t, "fb-agent")
		_, err := svc.RecordFeedback(ctx, engine.FeedbackCommand{
			CommandID: "fb-agent", SessionID: id, TargetID: claim,
			Verdict: engine.FeedbackCorrect, ExpectedVersion: 2, Snapshot: snap,
		}, agent)
		if !errors.Is(err, engine.ErrHumanActorRequired) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("invalid_verdict", func(t *testing.T) {
		svc, id, claim := openWithClaim(t, "fb-bad")
		_, err := svc.RecordFeedback(ctx, engine.FeedbackCommand{
			CommandID: "fb-bad", SessionID: id, TargetID: claim,
			Verdict: engine.FeedbackVerdict("bogus"), ExpectedVersion: 2, Snapshot: snap,
		}, human)
		if !errors.Is(err, engine.ErrFeedbackVerdict) {
			t.Fatalf("err = %v", err)
		}
	})
}
