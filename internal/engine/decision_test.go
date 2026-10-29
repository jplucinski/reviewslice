package engine_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
)

func TestDecision(t *testing.T) {
	ctx := context.Background()
	snap := review.SnapshotRef{RepoID: "repo", BaseSHA: "base", HeadSHA: "head"}
	human := engine.Actor{Kind: review.AuthorHuman, ID: "alice"}
	agent := engine.Actor{Kind: review.AuthorAgent, ID: "agent-1"}
	obligations := []review.RequirementID{"req-behavior", "req-runtime"}

	open := func(t *testing.T, commandID string) (*engine.Service, engine.SessionID) {
		t.Helper()
		svc := engine.NewSessionService(engine.NewMemoryStore(), nil)
		sess, err := svc.CreateSession(ctx, engine.CreateSessionCommand{
			CommandID: commandID,
			Snapshot:  snap,
		})
		if err != nil {
			t.Fatal(err)
		}
		return svc, sess.ID
	}

	t.Run("human_review_records_obligations", func(t *testing.T) {
		svc, id := open(t, "create-human")
		got, err := svc.RecordDecision(ctx, engine.DecisionCommand{
			CommandID:       "dec-1",
			SessionID:       id,
			NodeID:          "chg-1",
			Status:          engine.DecisionHumanReview,
			ExpectedVersion: 1,
			Snapshot:        snap,
			ObligationIDs:   obligations,
		}, human)
		if err != nil {
			t.Fatal(err)
		}
		if got.Version != 2 || len(got.ConfirmedObligations) != 2 {
			t.Fatalf("result = %+v", got)
		}
		if got.ConfirmedObligations[0] != "req-behavior" || got.ConfirmedObligations[1] != "req-runtime" {
			t.Fatalf("obligations = %+v", got.ConfirmedObligations)
		}
	})

	t.Run("agent_cannot_record_human_review", func(t *testing.T) {
		store := engine.NewMemoryStore()
		svc := engine.NewSessionService(store, nil)
		sess, err := svc.CreateSession(ctx, engine.CreateSessionCommand{CommandID: "create-agent-deny", Snapshot: snap})
		if err != nil {
			t.Fatal(err)
		}
		_, err = svc.RecordDecision(ctx, engine.DecisionCommand{
			CommandID:       "dec-agent",
			SessionID:       sess.ID,
			NodeID:          "chg-1",
			Status:          engine.DecisionHumanReview,
			ExpectedVersion: 1,
			Snapshot:        snap,
			ObligationIDs:   obligations,
		}, agent)
		if !errors.Is(err, engine.ErrHumanActorRequired) {
			t.Fatalf("err = %v", err)
		}
		agg, err := store.Load(ctx, sess.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(agg.Decisions) != 0 {
			t.Fatalf("decisions = %+v", agg.Decisions)
		}
	})

	t.Run("waiver_and_accepted_risk_require_rationale", func(t *testing.T) {
		svc, id := open(t, "create-rationale")
		for _, status := range []string{engine.DecisionWaived, engine.DecisionAcceptedRisk} {
			_, err := svc.RecordDecision(ctx, engine.DecisionCommand{
				CommandID:       "dec-" + status,
				SessionID:       id,
				NodeID:          "chg-1",
				Status:          status,
				ExpectedVersion: 1,
				Snapshot:        snap,
				ObligationIDs:   []review.RequirementID{"req-1"},
			}, human)
			if !errors.Is(err, engine.ErrRationaleRequired) {
				t.Fatalf("status %s err = %v", status, err)
			}
		}
		got, err := svc.RecordDecision(ctx, engine.DecisionCommand{
			CommandID:       "dec-waived",
			SessionID:       id,
			NodeID:          "chg-1",
			Status:          engine.DecisionWaived,
			Reason:          "out of scope for this release",
			ExpectedVersion: 1,
			Snapshot:        snap,
			ObligationIDs:   []review.RequirementID{"req-1"},
		}, human)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.ConfirmedObligations) != 1 || got.ConfirmedObligations[0] != "req-1" {
			t.Fatalf("result = %+v", got)
		}
	})

	t.Run("stale_snapshot_rejected", func(t *testing.T) {
		svc, id := open(t, "create-snap")
		stale := snap
		stale.HeadSHA = "other"
		_, err := svc.RecordDecision(ctx, engine.DecisionCommand{
			CommandID:       "dec-stale-snap",
			SessionID:       id,
			NodeID:          "chg-1",
			Status:          engine.DecisionHumanReview,
			ExpectedVersion: 1,
			Snapshot:        stale,
		}, human)
		if !errors.Is(err, engine.ErrStaleSnapshot) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("stale_expected_version_rejected", func(t *testing.T) {
		svc, id := open(t, "create-ver")
		_, err := svc.RecordDecision(ctx, engine.DecisionCommand{
			CommandID:       "dec-stale-ver",
			SessionID:       id,
			NodeID:          "chg-1",
			Status:          engine.DecisionHumanReview,
			ExpectedVersion: 0,
			Snapshot:        snap,
		}, human)
		if !errors.Is(err, engine.ErrVersionConflict) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("history_appends_without_overwrite", func(t *testing.T) {
		store := engine.NewMemoryStore()
		svc := engine.NewSessionService(store, nil)
		sess, err := svc.CreateSession(ctx, engine.CreateSessionCommand{CommandID: "create-hist", Snapshot: snap})
		if err != nil {
			t.Fatal(err)
		}
		first, err := svc.RecordDecision(ctx, engine.DecisionCommand{
			CommandID:       "dec-a",
			SessionID:       sess.ID,
			NodeID:          "chg-1",
			Status:          engine.DecisionHumanReview,
			Reason:          "first look",
			ExpectedVersion: 1,
			Snapshot:        snap,
			ObligationIDs:   []review.RequirementID{"req-a"},
		}, human)
		if err != nil {
			t.Fatal(err)
		}
		_, err = svc.RecordDecision(ctx, engine.DecisionCommand{
			CommandID:       "dec-b",
			SessionID:       sess.ID,
			NodeID:          "chg-1",
			Status:          engine.DecisionAcceptedRisk,
			Reason:          "risk stays visible",
			ExpectedVersion: first.Version,
			Snapshot:        snap,
			ObligationIDs:   []review.RequirementID{"req-b"},
		}, human)
		if err != nil {
			t.Fatal(err)
		}
		_, err = svc.RecordDecision(ctx, engine.DecisionCommand{
			CommandID:       "dec-c",
			SessionID:       sess.ID,
			NodeID:          "chg-1",
			Status:          engine.DecisionHumanReview,
			ExpectedVersion: first.Version,
			Snapshot:        snap,
		}, human)
		if !errors.Is(err, engine.ErrVersionConflict) {
			t.Fatalf("err = %v", err)
		}
		agg, err := store.Load(ctx, sess.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(agg.Decisions) != 2 {
			t.Fatalf("decisions = %+v", agg.Decisions)
		}
		if agg.Decisions[0].Status != engine.DecisionHumanReview || agg.Decisions[0].Reason != "first look" {
			t.Fatalf("first = %+v", agg.Decisions[0])
		}
		if agg.Decisions[0].ObligationIDs[0] != "req-a" || agg.Decisions[1].Status != engine.DecisionAcceptedRisk {
			t.Fatalf("history = %+v", agg.Decisions)
		}
		if agg.Decisions[1].Actor != human {
			t.Fatalf("actor = %+v", agg.Decisions[1].Actor)
		}
	})

	t.Run("propose_decision_does_not_satisfy_human_review", func(t *testing.T) {
		store := engine.NewMemoryStore()
		svc := engine.NewSessionService(store, nil)
		sess, err := svc.CreateSession(ctx, engine.CreateSessionCommand{CommandID: "create-prop", Snapshot: snap})
		if err != nil {
			t.Fatal(err)
		}
		got, err := svc.ProposeDecision(ctx, engine.DecisionCommand{
			CommandID:       "prop-1",
			SessionID:       sess.ID,
			NodeID:          "chg-1",
			Status:          engine.DecisionHumanReview,
			ExpectedVersion: 1,
			Snapshot:        snap,
			ObligationIDs:   obligations,
		}, agent)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.ConfirmedObligations) != 0 {
			t.Fatalf("proposal confirmed %+v", got.ConfirmedObligations)
		}
		agg, err := store.Load(ctx, sess.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(agg.Decisions) != 1 || agg.Decisions[0].Status != engine.DecisionProposed {
			t.Fatalf("record = %+v", agg.Decisions)
		}
		if agg.Decisions[0].Actor.Kind != review.AuthorAgent {
			t.Fatalf("actor = %+v", agg.Decisions[0].Actor)
		}
		_, err = svc.ProposeDecision(ctx, engine.DecisionCommand{
			CommandID:       "prop-human",
			SessionID:       sess.ID,
			NodeID:          "chg-1",
			Status:          engine.DecisionHumanReview,
			ExpectedVersion: got.Version,
			Snapshot:        snap,
		}, human)
		if !errors.Is(err, engine.ErrAgentActorRequired) {
			t.Fatalf("err = %v", err)
		}
	})
}
