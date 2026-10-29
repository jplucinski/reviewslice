package engine_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
)

func TestTracking(t *testing.T) {
	ctx := context.Background()
	snap := review.SnapshotRef{RepoID: "repo", BaseSHA: "base", HeadSHA: "head"}
	human := engine.Actor{Kind: review.AuthorHuman, ID: "alice"}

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

	visit := func(id engine.SessionID, commandID string, version engine.Version, lens, depth, projection string, kind engine.VisitKind) engine.VisitCommand {
		return engine.VisitCommand{
			CommandID:       commandID,
			SessionID:       id,
			NodeID:          "pay",
			Lens:            lens,
			Depth:           depth,
			Kind:            kind,
			Projection:      projection,
			ExpectedVersion: version,
			Snapshot:        snap,
		}
	}

	t.Run("repeated_visit_keeps_distinct_count", func(t *testing.T) {
		svc, id := open(t, "create-repeat")
		if _, err := svc.RecordVisit(ctx, visit(id, "v1", 1, "behavior", "architecture", "before", engine.VisitVisited), human); err != nil {
			t.Fatal(err)
		}
		got, err := svc.RecordVisit(ctx, visit(id, "v2", 2, "behavior", "source", "before", engine.VisitVisited), human)
		if err != nil {
			t.Fatal(err)
		}
		if got.Version != 3 {
			t.Fatalf("version = %d", got.Version)
		}
		report, err := svc.GetCoverage(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if report.VisitedDistinct != 1 || report.DeepestLevel != "source" {
			t.Fatalf("report = %+v", report)
		}
		if report.Satisfied != 0 || report.Denominator != 0 {
			t.Fatalf("coverage changed: %+v", report)
		}
	})

	t.Run("lens_and_depth_preserved", func(t *testing.T) {
		store := engine.NewMemoryStore()
		svc := engine.NewSessionService(store, nil)
		sess, err := svc.CreateSession(ctx, engine.CreateSessionCommand{CommandID: "create-lens", Snapshot: snap})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.RecordVisit(ctx, visit(sess.ID, "v1", 1, "contracts", "implementation", "after", engine.VisitVisited), human); err != nil {
			t.Fatal(err)
		}
		agg, err := store.Load(ctx, sess.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(agg.Visits) != 1 {
			t.Fatalf("visits = %+v", agg.Visits)
		}
		got := agg.Visits[0]
		if got.Lens != "contracts" || got.Depth != "implementation" || got.Actor != human || got.Snapshot != snap {
			t.Fatalf("visit = %+v", got)
		}
	})

	t.Run("reviewed_and_verified_stay_separate", func(t *testing.T) {
		store := engine.NewMemoryStore()
		svc := engine.NewSessionService(store, nil)
		sess, err := svc.CreateSession(ctx, engine.CreateSessionCommand{CommandID: "create-kinds", Snapshot: snap})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.RecordVisit(ctx, visit(sess.ID, "seen", 1, "behavior", "behavior", "before", engine.VisitVisited), human); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.RecordVisit(ctx, visit(sess.ID, "rev", 2, "behavior", "behavior", "before", engine.VisitReviewed), human); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.RecordVisit(ctx, visit(sess.ID, "ver", 3, "evidence", "source", "after", engine.VisitVerified), human); err != nil {
			t.Fatal(err)
		}
		agg, err := store.Load(ctx, sess.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(agg.Decisions) != 0 {
			t.Fatalf("decisions = %+v", agg.Decisions)
		}
		if len(agg.Visits) != 3 || agg.Visits[1].Kind != engine.VisitReviewed || agg.Visits[2].Kind != engine.VisitVerified {
			t.Fatalf("visits = %+v", agg.Visits)
		}
		report, err := svc.GetCoverage(ctx, sess.ID)
		if err != nil {
			t.Fatal(err)
		}
		if report.VisitedDistinct != 1 || report.Satisfied != 0 || report.DeepestLevel != "source" {
			t.Fatalf("report = %+v", report)
		}
	})

	t.Run("two_projections_do_not_double_coverage", func(t *testing.T) {
		svc, id := open(t, "create-proj")
		if _, err := svc.RecordVisit(ctx, visit(id, "base", 1, "behavior", "architecture", "before", engine.VisitVisited), human); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.RecordVisit(ctx, visit(id, "head", 2, "architecture", "source", "after", engine.VisitVisited), human); err != nil {
			t.Fatal(err)
		}
		report, err := svc.GetCoverage(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if report.VisitedDistinct != 1 || report.Denominator != 0 || report.Satisfied != 0 {
			t.Fatalf("report = %+v", report)
		}
		if report.DeepestLevel != "source" {
			t.Fatalf("depth = %q", report.DeepestLevel)
		}
	})

	t.Run("replay_does_not_append", func(t *testing.T) {
		store := engine.NewMemoryStore()
		svc := engine.NewSessionService(store, nil)
		sess, err := svc.CreateSession(ctx, engine.CreateSessionCommand{CommandID: "create-replay", Snapshot: snap})
		if err != nil {
			t.Fatal(err)
		}
		cmd := visit(sess.ID, "v1", 1, "behavior", "source", "after", engine.VisitVisited)
		if _, err := svc.RecordVisit(ctx, cmd, human); err != nil {
			t.Fatal(err)
		}
		cmd.ExpectedVersion = 99
		if _, err := svc.RecordVisit(ctx, cmd, human); err != nil {
			t.Fatal(err)
		}
		agg, err := store.Load(ctx, sess.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(agg.Visits) != 1 || agg.Version != 2 {
			t.Fatalf("aggregate = %+v", agg)
		}
	})

	t.Run("stale_snapshot", func(t *testing.T) {
		store := engine.NewMemoryStore()
		svc := engine.NewSessionService(store, nil)
		sess, err := svc.CreateSession(ctx, engine.CreateSessionCommand{CommandID: "create-stale", Snapshot: snap})
		if err != nil {
			t.Fatal(err)
		}
		cmd := visit(sess.ID, "v1", 1, "behavior", "source", "after", engine.VisitVisited)
		cmd.Snapshot.HeadSHA = "other"
		_, err = svc.RecordVisit(ctx, cmd, human)
		if !errors.Is(err, engine.ErrStaleSnapshot) {
			t.Fatalf("err = %v", err)
		}
		agg, err := store.Load(ctx, sess.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(agg.Visits) != 0 {
			t.Fatalf("visits = %+v", agg.Visits)
		}
	})

	t.Run("invalid_kind", func(t *testing.T) {
		svc, id := open(t, "create-kind")
		_, err := svc.RecordVisit(ctx, visit(id, "v1", 1, "behavior", "source", "after", "guess"), human)
		if !errors.Is(err, engine.ErrVisitKind) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("version_conflict", func(t *testing.T) {
		store := engine.NewMemoryStore()
		svc := engine.NewSessionService(store, nil)
		sess, err := svc.CreateSession(ctx, engine.CreateSessionCommand{CommandID: "create-ver", Snapshot: snap})
		if err != nil {
			t.Fatal(err)
		}
		_, err = svc.RecordVisit(ctx, visit(sess.ID, "v1", 0, "behavior", "source", "after", engine.VisitVisited), human)
		if !errors.Is(err, engine.ErrVersionConflict) {
			t.Fatalf("err = %v", err)
		}
		agg, err := store.Load(ctx, sess.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(agg.Visits) != 0 || agg.Version != 1 {
			t.Fatalf("aggregate = %+v", agg)
		}
	})
}
