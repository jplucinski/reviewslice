package engine_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
)

func TestApplyAuthoredGraph(t *testing.T) {
	ctx := context.Background()
	store := engine.NewMemoryStore()
	svc := engine.NewSessionService(store, nil)
	snap := review.SnapshotRef{RepoID: "repo", BaseSHA: "base-a", HeadSHA: "head-a"}
	sess, err := svc.CreateSession(ctx, engine.CreateSessionCommand{CommandID: "create-author", Snapshot: snap})
	if err != nil {
		t.Fatal(err)
	}
	prov := review.Provenance{AuthorKind: review.AuthorAgent, AuthorID: "local-agent", SchemaVersion: "1.0", Status: review.StatusUnknown, Snapshot: snap}
	graph := review.Graph{
		SchemaVersion: "1.0",
		GraphID:       "g-authored",
		Snapshot:      snap,
		Nodes: []review.Node{{
			ID: "ch", Type: review.NodeTypeChange, Title: "Indexed Java change", Provenance: prov,
		}, {
			ID: "f1", Type: review.NodeTypeBehavior, Title: "src/Sample.java", Provenance: prov,
		}},
		Edges: []review.Edge{{
			ID: "e1", FromID: "f1", Relation: "implements", ToID: "ch", Provenance: prov,
		}},
		Assessments: []review.Assessment{
			{Dimension: review.DimBehavior, Status: review.ImpactNotAnalyzed},
			{Dimension: review.DimArchitecture, Status: review.ImpactNotAnalyzed},
			{Dimension: review.DimData, Status: review.ImpactNotAnalyzed},
			{Dimension: review.DimContracts, Status: review.ImpactNotAnalyzed},
			{Dimension: review.DimIntegrations, Status: review.ImpactNotAnalyzed},
			{Dimension: review.DimRuntime, Status: review.ImpactNotAnalyzed},
		},
	}
	got, err := svc.ApplyAuthoredGraph(ctx, engine.ApplyAuthoredGraphCommand{
		CommandID: "author-1",
		SessionID: sess.ID,
		Snapshot:  snap,
		Graph:     graph,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.State != engine.SessionReviewable || got.Version != 2 || got.GraphID != "g-authored" {
		t.Fatalf("applied = %+v", got)
	}
	agg, err := store.Load(ctx, sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(agg.Graph.Nodes) != 2 || agg.Graph.Nodes[1].Title != "src/Sample.java" {
		t.Fatalf("graph = %+v", agg.Graph.Nodes)
	}
}

func TestSession(t *testing.T) {
	ctx := context.Background()
	store := engine.NewMemoryStore()
	svc := engine.NewSessionService(store, nil)

	snapA := review.SnapshotRef{RepoID: "repo", BaseSHA: "base-a", HeadSHA: "head-a"}
	snapB := review.SnapshotRef{RepoID: "repo", BaseSHA: "base-a", HeadSHA: "head-b"}

	t.Run("create_session", func(t *testing.T) {
		got, err := svc.CreateSession(ctx, engine.CreateSessionCommand{
			CommandID: "create-1",
			Snapshot:  snapA,
		})
		if err != nil {
			t.Fatal(err)
		}
		if got.ID != "sess-create-1" || got.State != engine.SessionCreated || got.Version != 1 {
			t.Fatalf("session = %+v", got)
		}
		if got.Snapshot != snapA || got.GraphSnap != snapA {
			t.Fatalf("snapshot = %+v graphSnap = %+v", got.Snapshot, got.GraphSnap)
		}
		if got.GraphID == "" {
			t.Fatal("expected graph id")
		}
	})

	t.Run("idempotent_replay", func(t *testing.T) {
		first, err := svc.CreateSession(ctx, engine.CreateSessionCommand{
			CommandID: "create-replay",
			Snapshot:  snapA,
		})
		if err != nil {
			t.Fatal(err)
		}
		second, err := svc.CreateSession(ctx, engine.CreateSessionCommand{
			CommandID: "create-replay",
			Snapshot:  snapA,
		})
		if err != nil {
			t.Fatal(err)
		}
		if first != second {
			t.Fatalf("first = %+v second = %+v", first, second)
		}
	})

	t.Run("idempotency_conflict", func(t *testing.T) {
		_, err := svc.CreateSession(ctx, engine.CreateSessionCommand{
			CommandID: "create-conflict",
			Snapshot:  snapA,
		})
		if err != nil {
			t.Fatal(err)
		}
		_, err = svc.CreateSession(ctx, engine.CreateSessionCommand{
			CommandID: "create-conflict",
			Snapshot:  snapB,
		})
		if !errors.Is(err, engine.ErrIdempotencyConflict) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("c10_invalid_transition", func(t *testing.T) {
		sess, err := svc.CreateSession(ctx, engine.CreateSessionCommand{
			CommandID: "create-c10",
			Snapshot:  snapA,
		})
		if err != nil {
			t.Fatal(err)
		}
		_, err = svc.TransitionSession(ctx, engine.SessionTransitionCommand{
			CommandID:       "jump-completed",
			SessionID:       sess.ID,
			To:              engine.SessionCompleted,
			ExpectedVersion: sess.Version,
		})
		if !errors.Is(err, engine.ErrInvalidTransition) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("c10_happy_path", func(t *testing.T) {
		sess, err := svc.CreateSession(ctx, engine.CreateSessionCommand{
			CommandID: "create-path",
			Snapshot:  snapA,
		})
		if err != nil {
			t.Fatal(err)
		}
		steps := []engine.SessionState{
			engine.SessionCollecting,
			engine.SessionAnalyzing,
			engine.SessionReviewable,
			engine.SessionInReview,
		}
		for i, to := range steps {
			sess, err = svc.TransitionSession(ctx, engine.SessionTransitionCommand{
				CommandID:       "step-" + string(rune('a'+i)),
				SessionID:       sess.ID,
				To:              to,
				ExpectedVersion: sess.Version,
			})
			if err != nil {
				t.Fatalf("step %s: %v", to, err)
			}
			if sess.State != to {
				t.Fatalf("state = %s want %s", sess.State, to)
			}
		}
	})

	t.Run("failed_job_does_not_close_review", func(t *testing.T) {
		sess, err := svc.CreateSession(ctx, engine.CreateSessionCommand{
			CommandID: "create-job",
			Snapshot:  snapA,
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, to := range []engine.SessionState{
			engine.SessionCollecting,
			engine.SessionAnalyzing,
			engine.SessionReviewable,
			engine.SessionInReview,
		} {
			sess, err = svc.TransitionSession(ctx, engine.SessionTransitionCommand{
				CommandID:       "job-" + string(to),
				SessionID:       sess.ID,
				To:              to,
				ExpectedVersion: sess.Version,
			})
			if err != nil {
				t.Fatal(err)
			}
		}
		sess, err = svc.ApplyJobOutcome(ctx, engine.JobOutcomeCommand{
			CommandID:       "job-failed",
			SessionID:       sess.ID,
			JobState:        engine.JobFailed,
			ExpectedVersion: sess.Version,
		})
		if err != nil {
			t.Fatal(err)
		}
		if sess.State != engine.SessionInReview {
			t.Fatalf("state = %s want IN_REVIEW", sess.State)
		}
	})

	t.Run("snapshot_versions_separate", func(t *testing.T) {
		sess, err := svc.CreateSession(ctx, engine.CreateSessionCommand{
			CommandID: "create-snap",
			Snapshot:  snapA,
		})
		if err != nil {
			t.Fatal(err)
		}
		firstGraph := sess.GraphID
		for _, to := range []engine.SessionState{
			engine.SessionCollecting,
			engine.SessionAnalyzing,
			engine.SessionReviewable,
			engine.SessionInReview,
			engine.SessionCompleted,
		} {
			sess, err = svc.TransitionSession(ctx, engine.SessionTransitionCommand{
				CommandID:       "snap-" + string(to),
				SessionID:       sess.ID,
				To:              to,
				ExpectedVersion: sess.Version,
			})
			if err != nil {
				t.Fatal(err)
			}
		}
		sess, err = svc.RefreshSnapshot(ctx, engine.RefreshSnapshotCommand{
			CommandID:       "snap-refresh",
			SessionID:       sess.ID,
			Snapshot:        snapB,
			ExpectedVersion: sess.Version,
		})
		if err != nil {
			t.Fatal(err)
		}
		if sess.State != engine.SessionInReview {
			t.Fatalf("state = %s", sess.State)
		}
		if sess.Snapshot != snapB || sess.GraphSnap != snapB {
			t.Fatalf("snapshots = %+v / %+v", sess.Snapshot, sess.GraphSnap)
		}
		if sess.GraphID == firstGraph {
			t.Fatalf("graph id unchanged: %s", sess.GraphID)
		}
		if sess.Version <= 1 {
			t.Fatalf("version = %d", sess.Version)
		}
	})
}
