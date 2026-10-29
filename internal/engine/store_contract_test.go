package engine_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
)

func TestStoreContract(t *testing.T) {
	ctx := context.Background()
	store := engine.NewMemoryStore()
	sid := engine.SessionID("sess-1")

	t.Run("first_commit", func(t *testing.T) {
		mut := engine.Mutation{
			Session: engine.SessionAggregate{
				ID:    sid,
				State: engine.SessionCreated,
			},
			ExpectedVersion: 0,
			CommandID:       "cmd-1",
			PayloadHash:     "hash-a",
			Result: engine.CommandResult{
				CommandID: "cmd-1",
				Version:   1,
			},
		}
		got, err := store.Commit(ctx, mut)
		if err != nil {
			t.Fatal(err)
		}
		if got.Version != 1 {
			t.Fatalf("result = %+v", got)
		}
		agg, err := store.Load(ctx, sid)
		if err != nil {
			t.Fatal(err)
		}
		if agg.Version != 1 || agg.State != engine.SessionCreated {
			t.Fatalf("aggregate = %+v", agg)
		}
	})

	t.Run("idempotent_replay", func(t *testing.T) {
		mut := engine.Mutation{
			Session:         engine.SessionAggregate{ID: sid, State: engine.SessionCollecting},
			ExpectedVersion: 99,
			CommandID:       "cmd-1",
			PayloadHash:     "hash-a",
			Result:          engine.CommandResult{CommandID: "cmd-1", Version: 1},
		}
		got, err := store.Commit(ctx, mut)
		if err != nil {
			t.Fatal(err)
		}
		if got.Version != 1 {
			t.Fatalf("replay result = %+v", got)
		}
		agg, _ := store.Load(ctx, sid)
		if agg.State != engine.SessionCreated {
			t.Fatalf("replay must not mutate aggregate: %+v", agg)
		}
	})

	t.Run("idempotency_conflict", func(t *testing.T) {
		mut := engine.Mutation{
			Session:         engine.SessionAggregate{ID: sid},
			ExpectedVersion: 1,
			CommandID:       "cmd-1",
			PayloadHash:     "hash-b",
			Result:          engine.CommandResult{CommandID: "cmd-1", Version: 2},
		}
		_, err := store.Commit(ctx, mut)
		if !errors.Is(err, engine.ErrIdempotencyConflict) {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("version_conflict", func(t *testing.T) {
		mut := engine.Mutation{
			Session:         engine.SessionAggregate{ID: sid, State: engine.SessionAnalyzing},
			ExpectedVersion: 0,
			CommandID:       "cmd-2",
			PayloadHash:     "hash-c",
			Result:          engine.CommandResult{CommandID: "cmd-2", Version: 2},
		}
		_, err := store.Commit(ctx, mut)
		if !errors.Is(err, engine.ErrVersionConflict) {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("second_commit_advances_version", func(t *testing.T) {
		mut := engine.Mutation{
			Session:         engine.SessionAggregate{ID: sid, State: engine.SessionCollecting},
			ExpectedVersion: 1,
			CommandID:       "cmd-2",
			PayloadHash:     "hash-c",
			Result:          engine.CommandResult{CommandID: "cmd-2", Version: 2},
		}
		got, err := store.Commit(ctx, mut)
		if err != nil {
			t.Fatal(err)
		}
		if got.Version != 2 {
			t.Fatalf("result = %+v", got)
		}
		agg, _ := store.Load(ctx, sid)
		if agg.Version != 2 || agg.State != engine.SessionCollecting {
			t.Fatalf("aggregate = %+v", agg)
		}
	})

	t.Run("visit_log_roundtrip", func(t *testing.T) {
		visitID := engine.SessionID("sess-visit")
		snap := review.SnapshotRef{RepoID: "repo", BaseSHA: "base", HeadSHA: "head"}
		actor := engine.Actor{Kind: review.AuthorHuman, ID: "alice"}
		cmd := engine.VisitCommand{
			CommandID:       "visit-1",
			SessionID:       visitID,
			NodeID:          "pay",
			Lens:            "behavior",
			Depth:           "source",
			Kind:            engine.VisitVisited,
			Projection:      "after",
			ExpectedVersion: 0,
			Snapshot:        snap,
		}
		visits := []engine.VisitRecord{
			{
				NodeID: cmd.NodeID, Lens: "behavior", Depth: "architecture", Kind: engine.VisitVisited,
				Projection: "before", Actor: actor, Snapshot: snap,
			},
			{
				NodeID: cmd.NodeID, Lens: cmd.Lens, Depth: cmd.Depth, Kind: engine.VisitReviewed,
				Projection: cmd.Projection, Actor: actor, Snapshot: snap,
			},
			{
				NodeID: cmd.NodeID, Lens: "evidence", Depth: "source", Kind: engine.VisitVerified,
				Projection: "after", Actor: actor, Snapshot: snap,
			},
		}
		mut := engine.Mutation{
			Session: engine.SessionAggregate{
				ID:       visitID,
				State:    engine.SessionInReview,
				Snapshot: snap,
				Visits:   visits,
			},
			ExpectedVersion: cmd.ExpectedVersion,
			CommandID:       cmd.CommandID,
			PayloadHash:     "hash-visit",
			Result:          engine.CommandResult{CommandID: cmd.CommandID, Version: 1},
		}
		if _, err := store.Commit(ctx, mut); err != nil {
			t.Fatal(err)
		}
		agg, err := store.Load(ctx, visitID)
		if err != nil {
			t.Fatal(err)
		}
		if len(agg.Visits) != 3 {
			t.Fatalf("visits = %+v", agg.Visits)
		}
		if agg.Visits[0].Lens != "behavior" || agg.Visits[0].Depth != "architecture" || agg.Visits[0].Projection != "before" {
			t.Fatalf("first projection = %+v", agg.Visits[0])
		}
		if agg.Visits[1].Kind != engine.VisitReviewed || agg.Visits[1].Depth != "source" || agg.Visits[1].Lens != "behavior" {
			t.Fatalf("reviewed = %+v", agg.Visits[1])
		}
		if agg.Visits[2].Kind != engine.VisitVerified || agg.Visits[2].Actor != actor || agg.Visits[2].Snapshot != snap {
			t.Fatalf("verified = %+v", agg.Visits[2])
		}
	})

	t.Run("feedback_log_roundtrip", func(t *testing.T) {
		feedID := engine.SessionID("sess-feedback")
		snap := review.SnapshotRef{RepoID: "repo", BaseSHA: "base", HeadSHA: "head-sha"}
		actor := engine.Actor{Kind: review.AuthorHuman, ID: "alice"}
		log := []engine.FeedbackRecord{
			{
				TargetID: "claim-1",
				Verdict:  engine.FeedbackCorrect,
				Comment:  "matches diff",
				Actor:    actor,
				Snapshot: snap,
			},
			{
				TargetID:         "claim-2",
				Verdict:          engine.FeedbackIncorrect,
				Comment:          "wrong invariant",
				Actor:            actor,
				Snapshot:         snap,
				CorrectionNodeID: "claim-2/fb-cmd-2",
			},
		}
		mut := engine.Mutation{
			Session: engine.SessionAggregate{
				ID:       feedID,
				State:    engine.SessionInReview,
				Snapshot: snap,
				Feedback: log,
			},
			ExpectedVersion: 0,
			CommandID:       "fb-store",
			PayloadHash:     "hash-fb",
			Result:          engine.CommandResult{CommandID: "fb-store", Version: 1},
		}
		if _, err := store.Commit(ctx, mut); err != nil {
			t.Fatal(err)
		}
		agg, err := store.Load(ctx, feedID)
		if err != nil {
			t.Fatal(err)
		}
		if len(agg.Feedback) != 2 {
			t.Fatalf("feedback = %+v", agg.Feedback)
		}
		if agg.Feedback[0].Verdict != engine.FeedbackCorrect || agg.Feedback[0].Snapshot.HeadSHA != "head-sha" {
			t.Fatalf("first = %+v", agg.Feedback[0])
		}
		if agg.Feedback[1].CorrectionNodeID != "claim-2/fb-cmd-2" || agg.Feedback[1].Verdict != engine.FeedbackIncorrect {
			t.Fatalf("second = %+v", agg.Feedback[1])
		}
	})
}
