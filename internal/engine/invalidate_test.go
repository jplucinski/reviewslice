package engine_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
)

func TestInvalidate(t *testing.T) {
	ctx := context.Background()
	snap := review.SnapshotRef{RepoID: "repo", BaseSHA: "base", HeadSHA: "head"}
	prov := review.Provenance{
		AuthorKind:    review.AuthorTool,
		AuthorID:      "gradle-test",
		CreatedAt:     time.Date(2026, 10, 29, 12, 0, 0, 0, time.UTC),
		SchemaVersion: source.SchemaVersion,
		Snapshot:      snap,
		Status:        review.StatusFact,
	}

	t.Run("changed_hash_stales_evidence_and_decision", func(t *testing.T) {
		ev := passedEvidence("ev-1", "a.go", "h1", snap, prov)
		chg := review.Node{ID: "chg-1", Type: review.NodeTypeChange, Title: "edit a"}
		note := review.Node{ID: "note-1", Type: review.NodeTypeQuestion, Title: "unrelated"}
		edges := []review.Edge{{
			ID:       "e-chg-ev",
			FromID:   "chg-1",
			Relation: "supports",
			ToID:     "ev-1",
		}}
		decEv := humanDecision("ev-1", snap, "checked evidence", "req-ev")
		decChg := humanDecision("chg-1", snap, "checked change", "req-chg")
		decNote := humanDecision("note-1", snap, "aside", "req-note")
		svc, store, id, before := seedSession(t, "changed", snap, []review.Node{ev, chg, note}, edges, []engine.DecisionRecord{decEv, decChg, decNote})

		next := snap
		next.HeadSHA = "head-2"
		view := &scriptView{changes: []engine.SourceChange{{
			Path: "a.go", PrevHash: "h1", NextHash: "h2",
		}}}
		engine.BindInvalidationView(svc, view)

		got, err := svc.UpdateSnapshot(ctx, engine.UpdateSnapshotCommand{
			CommandID: "upd-changed",
			SessionID: id,
			Snapshot:  next,
		})
		if err != nil {
			t.Fatal(err)
		}
		if view.srcCalls != 1 || view.depCalls != 1 {
			t.Fatalf("view calls src=%d dep=%d", view.srcCalls, view.depCalls)
		}
		if view.gotPrev != snap || view.gotNext != next {
			t.Fatalf("view prev=%+v next=%+v", view.gotPrev, view.gotNext)
		}
		if got.CommandID != "upd-changed" || got.Version != before+1 {
			t.Fatalf("result = %+v", got)
		}
		after := mustLoad(t, store, id)
		if after.Version != before+1 || after.Snapshot != next || after.Graph.Snapshot != next {
			t.Fatalf("aggregate snapshot/version = %+v graph=%+v", after.Snapshot, after.Graph.Snapshot)
		}
		gotEv := findNode(t, after.Graph.Nodes, "ev-1")
		if gotEv.Subtype != string(review.OutcomeStale) {
			t.Fatalf("subtype = %q", gotEv.Subtype)
		}
		if !reflect.DeepEqual(gotEv.Provenance, ev.Provenance) {
			t.Fatalf("provenance = %+v", gotEv.Provenance)
		}
		if !reflect.DeepEqual(gotEv.SourceRefs, ev.SourceRefs) {
			t.Fatalf("source refs = %+v", gotEv.SourceRefs)
		}
		if !reflect.DeepEqual(findNode(t, after.Graph.Nodes, "chg-1"), chg) {
			t.Fatal("non-evidence node changed")
		}
		if len(after.Decisions) != 5 {
			t.Fatalf("decisions = %+v", after.Decisions)
		}
		if !reflect.DeepEqual(after.Decisions[0], decEv) || !reflect.DeepEqual(after.Decisions[1], decChg) || !reflect.DeepEqual(after.Decisions[2], decNote) {
			t.Fatalf("history edited: %+v", after.Decisions[:3])
		}
		assertStaleDecision(t, after.Decisions[3], decEv, next)
		assertStaleDecision(t, after.Decisions[4], decChg, next)
		if after.Decisions[3].Status != engine.DecisionStale {
			t.Fatalf("later status = %q", after.Decisions[3].Status)
		}
	})

	t.Run("unchanged_hash_keeps_outcome", func(t *testing.T) {
		ev := passedEvidence("ev-1", "a.go", "h1", snap, prov)
		dec := humanDecision("ev-1", snap, "checked", "req-1")
		svc, store, id, before := seedSession(t, "unchanged", snap, []review.Node{ev}, nil, []engine.DecisionRecord{dec})
		next := snap
		next.HeadSHA = "head-2"
		view := &scriptView{changes: []engine.SourceChange{{
			Path: "a.go", PrevHash: "h1", NextHash: "h1",
		}}}
		engine.BindInvalidationView(svc, view)

		got, err := svc.UpdateSnapshot(ctx, engine.UpdateSnapshotCommand{
			CommandID: "upd-unchanged",
			SessionID: id,
			Snapshot:  next,
		})
		if err != nil {
			t.Fatal(err)
		}
		if got.Version != before+1 {
			t.Fatalf("result = %+v", got)
		}
		after := mustLoad(t, store, id)
		if after.Snapshot != next || after.Graph.Snapshot != next {
			t.Fatalf("snapshot = %+v graph=%+v", after.Snapshot, after.Graph.Snapshot)
		}
		if !reflect.DeepEqual(findNode(t, after.Graph.Nodes, "ev-1"), ev) {
			t.Fatalf("evidence changed: %+v", findNode(t, after.Graph.Nodes, "ev-1"))
		}
		if len(after.Decisions) != 1 || !reflect.DeepEqual(after.Decisions[0], dec) {
			t.Fatalf("decisions = %+v", after.Decisions)
		}
	})

	t.Run("uncertain_cross_widens_stale", func(t *testing.T) {
		evA := passedEvidence("ev-a", "a.go", "ha", snap, prov)
		evB := passedEvidence("ev-b", "b.go", "hb", snap, prov)
		dec := humanDecision("ev-a", snap, "checked a", "req-a")
		svc, store, id, _ := seedSession(t, "uncertain", snap, []review.Node{evA, evB}, nil, []engine.DecisionRecord{dec})
		next := snap
		next.HeadSHA = "head-2"
		view := &scriptView{
			changes: []engine.SourceChange{
				{Path: "a.go", PrevHash: "ha", NextHash: "ha"},
				{Path: "b.go", PrevHash: "hb", NextHash: "hb2"},
			},
			deps: source.DependencyIndex{
				SchemaVersion: source.SchemaVersion,
				Snapshot:      next,
				Edges: []source.Dependency{{
					From: review.SourceRef{Path: "a.go", ContentHash: "ha"},
					To:   review.SourceRef{Path: "b.go", ContentHash: "hb"},
					Kind: "cross",
				}},
				Unresolved: []source.Candidate{{
					Name:      "Client",
					Certainty: source.CertaintyUnknown,
					SourceRefs: []review.SourceRef{{
						Path:        "b.go",
						ContentHash: "hb",
					}},
				}},
			},
		}
		engine.BindInvalidationView(svc, view)
		if _, err := svc.UpdateSnapshot(ctx, engine.UpdateSnapshotCommand{
			CommandID: "upd-uncertain",
			SessionID: id,
			Snapshot:  next,
		}); err != nil {
			t.Fatal(err)
		}
		after := mustLoad(t, store, id)
		gotA := findNode(t, after.Graph.Nodes, "ev-a")
		gotB := findNode(t, after.Graph.Nodes, "ev-b")
		if gotA.Subtype != string(review.OutcomeStale) || gotB.Subtype != string(review.OutcomeStale) {
			t.Fatalf("a=%q b=%q", gotA.Subtype, gotB.Subtype)
		}
		if !reflect.DeepEqual(gotA.Provenance, evA.Provenance) || !reflect.DeepEqual(gotB.Provenance, evB.Provenance) {
			t.Fatal("provenance rewritten")
		}
		if len(after.Decisions) != 2 || !reflect.DeepEqual(after.Decisions[0], dec) {
			t.Fatalf("decisions = %+v", after.Decisions)
		}
		assertStaleDecision(t, after.Decisions[1], dec, next)
	})

	t.Run("uncertain_rename_widens_stale", func(t *testing.T) {
		evA := passedEvidence("ev-a", "Old.java", "ha", snap, prov)
		evB := passedEvidence("ev-b", "New.java", "hb", snap, prov)
		dec := humanDecision("ev-a", snap, "checked old name", "req-a")
		svc, store, id, _ := seedSession(t, "rename", snap, []review.Node{evA, evB}, nil, []engine.DecisionRecord{dec})
		next := snap
		next.HeadSHA = "head-2"
		view := &scriptView{
			changes: []engine.SourceChange{
				{Path: "Old.java", PrevHash: "ha", NextHash: "ha"},
				{Path: "New.java", PrevHash: "hb", NextHash: "hb2"},
			},
			deps: source.DependencyIndex{
				SchemaVersion: source.SchemaVersion,
				Snapshot:      next,
				Edges: []source.Dependency{{
					From: review.SourceRef{Path: "Old.java", ContentHash: "ha"},
					To:   review.SourceRef{Path: "New.java", ContentHash: "hb"},
					Kind: "rename",
				}},
				Unresolved: []source.Candidate{{
					Name:      "Old",
					Certainty: source.CertaintyUnknown,
					SourceRefs: []review.SourceRef{{
						Path:        "Old.java",
						ContentHash: "ha",
					}},
				}},
			},
		}
		engine.BindInvalidationView(svc, view)
		if _, err := svc.UpdateSnapshot(ctx, engine.UpdateSnapshotCommand{
			CommandID: "upd-rename",
			SessionID: id,
			Snapshot:  next,
		}); err != nil {
			t.Fatal(err)
		}
		after := mustLoad(t, store, id)
		if findNode(t, after.Graph.Nodes, "ev-a").Subtype != string(review.OutcomeStale) {
			t.Fatal("rename did not stale the unchanged path")
		}
		if findNode(t, after.Graph.Nodes, "ev-b").Subtype != string(review.OutcomeStale) {
			t.Fatal("rename did not stale the changed path")
		}
		if len(after.Decisions) != 2 || !reflect.DeepEqual(after.Decisions[0], dec) {
			t.Fatalf("decisions = %+v", after.Decisions)
		}
		assertStaleDecision(t, after.Decisions[1], dec, next)
	})

	t.Run("certain_cross_does_not_widen", func(t *testing.T) {
		evA := passedEvidence("ev-a", "a.go", "ha", snap, prov)
		evB := passedEvidence("ev-b", "b.go", "hb", snap, prov)
		decA := humanDecision("ev-a", snap, "checked a", "req-a")
		decB := humanDecision("ev-b", snap, "checked b", "req-b")
		svc, store, id, _ := seedSession(t, "certain", snap, []review.Node{evA, evB}, nil, []engine.DecisionRecord{decA, decB})
		next := snap
		next.HeadSHA = "head-2"
		view := &scriptView{
			changes: []engine.SourceChange{
				{Path: "a.go", PrevHash: "ha", NextHash: "ha"},
				{Path: "b.go", PrevHash: "hb", NextHash: "hb2"},
			},
			deps: source.DependencyIndex{
				SchemaVersion: source.SchemaVersion,
				Edges: []source.Dependency{{
					From: review.SourceRef{Path: "a.go", ContentHash: "ha"},
					To:   review.SourceRef{Path: "b.go", ContentHash: "hb"},
					Kind: "cross",
				}},
				Unresolved: []source.Candidate{{
					Name:      "Client",
					Certainty: source.CertaintyFact,
					SourceRefs: []review.SourceRef{{
						Path:        "b.go",
						ContentHash: "hb",
					}},
				}},
			},
		}
		engine.BindInvalidationView(svc, view)
		if _, err := svc.UpdateSnapshot(ctx, engine.UpdateSnapshotCommand{
			CommandID: "upd-certain",
			SessionID: id,
			Snapshot:  next,
		}); err != nil {
			t.Fatal(err)
		}
		after := mustLoad(t, store, id)
		gotA := findNode(t, after.Graph.Nodes, "ev-a")
		gotB := findNode(t, after.Graph.Nodes, "ev-b")
		if !reflect.DeepEqual(gotA, evA) {
			t.Fatalf("unchanged evidence = %+v", gotA)
		}
		if gotB.Subtype != string(review.OutcomeStale) {
			t.Fatalf("changed subtype = %q", gotB.Subtype)
		}
		if !reflect.DeepEqual(gotB.Provenance, evB.Provenance) {
			t.Fatal("provenance rewritten")
		}
		if len(after.Decisions) != 3 {
			t.Fatalf("decisions = %+v", after.Decisions)
		}
		if !reflect.DeepEqual(after.Decisions[0], decA) || !reflect.DeepEqual(after.Decisions[1], decB) {
			t.Fatalf("history edited: %+v", after.Decisions[:2])
		}
		assertStaleDecision(t, after.Decisions[2], decB, next)
	})

	t.Run("missing_view_is_conservative", func(t *testing.T) {
		ev := passedEvidence("ev-1", "a.go", "h1", snap, prov)
		dec := humanDecision("ev-1", snap, "checked", "req-1")
		svc, store, id, before := seedSession(t, "noview", snap, []review.Node{ev}, nil, []engine.DecisionRecord{dec})
		next := snap
		next.HeadSHA = "head-2"
		got, err := svc.UpdateSnapshot(ctx, engine.UpdateSnapshotCommand{
			CommandID: "upd-noview",
			SessionID: id,
			Snapshot:  next,
		})
		if err != nil {
			t.Fatal(err)
		}
		if got.Version != before+1 {
			t.Fatalf("result = %+v", got)
		}
		after := mustLoad(t, store, id)
		gotEv := findNode(t, after.Graph.Nodes, "ev-1")
		if gotEv.Subtype != string(review.OutcomeStale) {
			t.Fatalf("subtype = %q", gotEv.Subtype)
		}
		if !reflect.DeepEqual(gotEv.Provenance, ev.Provenance) {
			t.Fatal("provenance rewritten")
		}
		if len(after.Decisions) != 2 || !reflect.DeepEqual(after.Decisions[0], dec) {
			t.Fatalf("decisions = %+v", after.Decisions)
		}
		if after.Decisions[1].Status != engine.DecisionStale {
			t.Fatalf("later status = %q", after.Decisions[1].Status)
		}
	})

	t.Run("same_snapshot_does_not_commit", func(t *testing.T) {
		ev := passedEvidence("ev-1", "a.go", "h1", snap, prov)
		dec := humanDecision("ev-1", snap, "checked", "req-1")
		svc, store, id, before := seedSession(t, "same", snap, []review.Node{ev}, nil, []engine.DecisionRecord{dec})
		view := &scriptView{err: errors.New("view must not be called")}
		engine.BindInvalidationView(svc, view)
		got, err := svc.UpdateSnapshot(ctx, engine.UpdateSnapshotCommand{
			CommandID: "upd-same",
			SessionID: id,
			Snapshot:  snap,
		})
		if err != nil {
			t.Fatal(err)
		}
		if view.srcCalls != 0 || view.depCalls != 0 {
			t.Fatalf("view calls src=%d dep=%d", view.srcCalls, view.depCalls)
		}
		if got.CommandID != "upd-same" || got.Version != before {
			t.Fatalf("result = %+v", got)
		}
		after := mustLoad(t, store, id)
		if after.Version != before || after.Snapshot != snap {
			t.Fatalf("version=%d snapshot=%+v", after.Version, after.Snapshot)
		}
		if !reflect.DeepEqual(findNode(t, after.Graph.Nodes, "ev-1"), ev) {
			t.Fatal("evidence changed")
		}
		if len(after.Decisions) != 1 || !reflect.DeepEqual(after.Decisions[0], dec) {
			t.Fatalf("decisions = %+v", after.Decisions)
		}
	})

	t.Run("history_remains_after_load", func(t *testing.T) {
		ev := passedEvidence("ev-1", "a.go", "h1", snap, prov)
		dec := humanDecision("ev-1", snap, "checked", "req-1")
		svc, store, id, _ := seedSession(t, "history", snap, []review.Node{ev}, nil, []engine.DecisionRecord{dec})
		next := snap
		next.HeadSHA = "head-2"
		engine.BindInvalidationView(svc, &scriptView{changes: []engine.SourceChange{{
			Path: "a.go", PrevHash: "h1", NextHash: "h2",
		}}})
		if _, err := svc.UpdateSnapshot(ctx, engine.UpdateSnapshotCommand{
			CommandID: "upd-history",
			SessionID: id,
			Snapshot:  next,
		}); err != nil {
			t.Fatal(err)
		}
		after := mustLoad(t, store, id)
		if len(after.Decisions) < 1 || !reflect.DeepEqual(after.Decisions[0], dec) {
			t.Fatalf("original decision = %+v", after.Decisions)
		}
		found := findNode(t, after.Graph.Nodes, "ev-1")
		if found.ID != ev.ID {
			t.Fatalf("evidence id = %q", found.ID)
		}
	})

	t.Run("view_error_does_not_commit", func(t *testing.T) {
		ev := passedEvidence("ev-1", "a.go", "h1", snap, prov)
		dec := humanDecision("ev-1", snap, "checked", "req-1")
		svc, store, id, before := seedSession(t, "viewerr", snap, []review.Node{ev}, nil, []engine.DecisionRecord{dec})
		next := snap
		next.HeadSHA = "head-2"
		viewErr := errors.New("index unavailable")
		engine.BindInvalidationView(svc, &scriptView{err: viewErr})
		_, err := svc.UpdateSnapshot(ctx, engine.UpdateSnapshotCommand{
			CommandID: "upd-viewerr",
			SessionID: id,
			Snapshot:  next,
		})
		if !errors.Is(err, viewErr) {
			t.Fatalf("err = %v", err)
		}
		after := mustLoad(t, store, id)
		if after.Version != before || after.Snapshot != snap {
			t.Fatalf("version=%d snapshot=%+v", after.Version, after.Snapshot)
		}
		gotEv := findNode(t, after.Graph.Nodes, "ev-1")
		if gotEv.Subtype != string(review.OutcomePassed) || !reflect.DeepEqual(gotEv, ev) {
			t.Fatalf("evidence = %+v", gotEv)
		}
		if len(after.Decisions) != 1 || !reflect.DeepEqual(after.Decisions[0], dec) {
			t.Fatalf("decisions = %+v", after.Decisions)
		}
	})

	t.Run("replay_is_idempotent", func(t *testing.T) {
		ev := passedEvidence("ev-1", "a.go", "h1", snap, prov)
		dec := humanDecision("ev-1", snap, "checked", "req-1")
		svc, store, id, _ := seedSession(t, "replay", snap, []review.Node{ev}, nil, []engine.DecisionRecord{dec})
		next := snap
		next.HeadSHA = "head-2"
		engine.BindInvalidationView(svc, &scriptView{changes: []engine.SourceChange{{
			Path: "a.go", PrevHash: "h1", NextHash: "h2",
		}}})
		cmd := engine.UpdateSnapshotCommand{CommandID: "upd-replay", SessionID: id, Snapshot: next}
		first, err := svc.UpdateSnapshot(ctx, cmd)
		if err != nil {
			t.Fatal(err)
		}
		second, err := svc.UpdateSnapshot(ctx, cmd)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(second, first) {
			t.Fatalf("first=%+v second=%+v", first, second)
		}
		after := mustLoad(t, store, id)
		if len(after.Decisions) != 2 {
			t.Fatalf("decisions = %+v", after.Decisions)
		}
		if after.Decisions[0].Status != engine.DecisionHumanReview || after.Decisions[1].Status != engine.DecisionStale {
			t.Fatalf("decisions = %+v", after.Decisions)
		}
	})

	t.Run("missing_store", func(t *testing.T) {
		svc := engine.NewSessionService(nil, nil)
		_, err := svc.UpdateSnapshot(ctx, engine.UpdateSnapshotCommand{
			CommandID: "upd-nostore",
			SessionID: "sess-x",
			Snapshot:  snap,
		})
		if !errors.Is(err, engine.ErrSessionStoreRequired) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("session_not_found", func(t *testing.T) {
		svc := engine.NewSessionService(engine.NewMemoryStore(), nil)
		_, err := svc.UpdateSnapshot(ctx, engine.UpdateSnapshotCommand{
			CommandID: "upd-missing",
			SessionID: "missing",
			Snapshot:  snap,
		})
		if err == nil || err.Error() != "session not found" {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("context_canceled", func(t *testing.T) {
		ev := passedEvidence("ev-1", "a.go", "h1", snap, prov)
		dec := humanDecision("ev-1", snap, "checked", "req-1")
		svc, store, id, before := seedSession(t, "cancel", snap, []review.Node{ev}, nil, []engine.DecisionRecord{dec})
		next := snap
		next.HeadSHA = "head-2"
		cancelCtx, cancel := context.WithCancel(ctx)
		cancel()
		_, err := svc.UpdateSnapshot(cancelCtx, engine.UpdateSnapshotCommand{
			CommandID: "upd-cancel",
			SessionID: id,
			Snapshot:  next,
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v", err)
		}
		after := mustLoad(t, store, id)
		if after.Version != before {
			t.Fatalf("version = %d", after.Version)
		}
		if findNode(t, after.Graph.Nodes, "ev-1").Subtype != string(review.OutcomePassed) {
			t.Fatal("evidence changed")
		}
	})

	t.Run("idempotency_conflict", func(t *testing.T) {
		ev := passedEvidence("ev-1", "a.go", "h1", snap, prov)
		dec := humanDecision("ev-1", snap, "checked", "req-1")
		svc, store, id, _ := seedSession(t, "conflict", snap, []review.Node{ev}, nil, []engine.DecisionRecord{dec})
		head2 := snap
		head2.HeadSHA = "head-2"
		head3 := snap
		head3.HeadSHA = "head-3"
		engine.BindInvalidationView(svc, &scriptView{changes: []engine.SourceChange{{
			Path: "a.go", PrevHash: "h1", NextHash: "h2",
		}}})
		if _, err := svc.UpdateSnapshot(ctx, engine.UpdateSnapshotCommand{
			CommandID: "upd-conflict",
			SessionID: id,
			Snapshot:  head2,
		}); err != nil {
			t.Fatal(err)
		}
		_, err := svc.UpdateSnapshot(ctx, engine.UpdateSnapshotCommand{
			CommandID: "upd-conflict",
			SessionID: id,
			Snapshot:  head3,
		})
		if !errors.Is(err, engine.ErrIdempotencyConflict) {
			t.Fatalf("err = %v", err)
		}
		after := mustLoad(t, store, id)
		if after.Snapshot != head2 || len(after.Decisions) != 2 {
			t.Fatalf("snapshot=%+v decisions=%+v", after.Snapshot, after.Decisions)
		}
		if after.Decisions[0].Status != engine.DecisionHumanReview || after.Decisions[1].Status != engine.DecisionStale {
			t.Fatalf("decisions = %+v", after.Decisions)
		}
	})
}

type scriptView struct {
	changes  []engine.SourceChange
	deps     source.DependencyIndex
	err      error
	srcCalls int
	depCalls int
	gotPrev  review.SnapshotRef
	gotNext  review.SnapshotRef
}

func (v *scriptView) SourceChanges(ctx context.Context, prev, next review.SnapshotRef) ([]engine.SourceChange, error) {
	v.srcCalls++
	v.gotPrev = prev
	v.gotNext = next
	if v.err != nil {
		return nil, v.err
	}
	return v.changes, nil
}

func (v *scriptView) Dependencies(ctx context.Context, snapshot review.SnapshotRef) (source.DependencyIndex, error) {
	v.depCalls++
	if err := ctx.Err(); err != nil {
		return source.DependencyIndex{}, err
	}
	if v.err != nil {
		return source.DependencyIndex{}, v.err
	}
	return v.deps, nil
}

func passedEvidence(id, path, hash string, snap review.SnapshotRef, prov review.Provenance) review.Node {
	return review.Node{
		ID:      review.NodeID(id),
		Type:    review.NodeTypeEvidence,
		Subtype: string(review.OutcomePassed),
		Title:   path,
		SourceRefs: []review.SourceRef{{
			Snapshot:    snap,
			Side:        review.SideHead,
			Path:        path,
			ContentHash: hash,
		}},
		Provenance: prov,
	}
}

func humanDecision(node review.NodeID, snap review.SnapshotRef, reason, obligation string) engine.DecisionRecord {
	return engine.DecisionRecord{
		NodeID:        node,
		Status:        engine.DecisionHumanReview,
		Actor:         engine.Actor{Kind: review.AuthorHuman, ID: "alice"},
		Reason:        reason,
		Snapshot:      snap,
		ObligationIDs: []review.RequirementID{review.RequirementID(obligation)},
	}
}

func seedSession(t *testing.T, name string, snap review.SnapshotRef, nodes []review.Node, edges []review.Edge, decisions []engine.DecisionRecord) (*engine.Service, *engine.MemoryStore, engine.SessionID, engine.Version) {
	t.Helper()
	store := engine.NewMemoryStore()
	svc := engine.NewSessionService(store, nil)
	sess, err := svc.CreateSession(context.Background(), engine.CreateSessionCommand{
		CommandID: "create-" + name,
		Snapshot:  snap,
	})
	if err != nil {
		t.Fatal(err)
	}
	agg, err := store.Load(context.Background(), sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	agg.Graph.Nodes = nodes
	agg.Graph.Edges = edges
	agg.Decisions = decisions
	got, err := store.Commit(context.Background(), engine.Mutation{
		Session:         agg,
		ExpectedVersion: agg.Version,
		CommandID:       "seed-" + name,
		PayloadHash:     "seed-" + name,
		Result:          engine.CommandResult{CommandID: "seed-" + name, Version: agg.Version + 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	return svc, store, sess.ID, got.Version
}

func mustLoad(t *testing.T, store *engine.MemoryStore, id engine.SessionID) engine.SessionAggregate {
	t.Helper()
	agg, err := store.Load(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return agg
}

func findNode(t *testing.T, nodes []review.Node, id review.NodeID) review.Node {
	t.Helper()
	for _, n := range nodes {
		if n.ID == id {
			return n
		}
	}
	t.Fatalf("node %s missing", id)
	return review.Node{}
}

func assertStaleDecision(t *testing.T, got, prev engine.DecisionRecord, snap review.SnapshotRef) {
	t.Helper()
	if got.NodeID != prev.NodeID || got.Status != engine.DecisionStale || got.Actor != prev.Actor {
		t.Fatalf("stale decision = %+v", got)
	}
	if got.Reason != "invalidated" || got.Snapshot != snap {
		t.Fatalf("stale decision = %+v", got)
	}
	if !reflect.DeepEqual(got.ObligationIDs, prev.ObligationIDs) {
		t.Fatalf("obligations = %+v", got.ObligationIDs)
	}
}
