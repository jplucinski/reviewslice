package sqlite_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/jedrz/changegraph/internal/adapters/sqlite"
	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
	_ "modernc.org/sqlite"
)

func openTestStore(t *testing.T) (*sqlite.Store, string) {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "sessions.db")
	store, err := sqlite.New(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	return store, path
}

func TestSave(t *testing.T) {
	ctx := context.Background()

	t.Run("wal_and_foreign_keys", func(t *testing.T) {
		store, path := openTestStore(t)
		defer store.Close()
		db := openDBFile(t, path)
		defer db.Close()
		var mode string
		if err := db.QueryRowContext(ctx, `PRAGMA journal_mode`).Scan(&mode); err != nil {
			t.Fatal(err)
		}
		if mode != "wal" {
			t.Fatalf("journal_mode = %q", mode)
		}
		var fk int
		if err := db.QueryRowContext(ctx, `PRAGMA foreign_keys`).Scan(&fk); err != nil {
			t.Fatal(err)
		}
		if fk != 1 {
			t.Fatalf("foreign_keys = %d", fk)
		}
	})

	t.Run("first_commit_persists_graph", func(t *testing.T) {
		store, _ := openTestStore(t)
		defer store.Close()
		sid := engine.SessionID("sess-graph")
		mut := engine.Mutation{
			Session: engine.SessionAggregate{
				ID:    sid,
				State: engine.SessionCreated,
				Graph: review.Graph{
					SchemaVersion: "1.0",
					GraphID:       review.GraphID("g1"),
				},
				Decisions: []engine.DecisionRecord{
					{NodeID: review.NodeID("n1"), Status: "accepted"},
				},
			},
			ExpectedVersion: 0,
			CommandID:       "cmd-1",
			PayloadHash:     "hash-a",
			Result:          engine.CommandResult{CommandID: "cmd-1", Version: 1},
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
		if agg.Version != 1 || agg.Graph.GraphID != review.GraphID("g1") || len(agg.Decisions) != 1 {
			t.Fatalf("aggregate = %+v", agg)
		}
	})

	t.Run("contract_idempotent_replay", func(t *testing.T) {
		store, _ := openTestStore(t)
		defer store.Close()
		sid := engine.SessionID("sess-replay")
		first := engine.Mutation{
			Session:         engine.SessionAggregate{ID: sid, State: engine.SessionCreated},
			ExpectedVersion: 0,
			CommandID:       "cmd-1",
			PayloadHash:     "hash-a",
			Result:          engine.CommandResult{CommandID: "cmd-1", Version: 1},
		}
		if _, err := store.Commit(ctx, first); err != nil {
			t.Fatal(err)
		}
		replay := engine.Mutation{
			Session:         engine.SessionAggregate{ID: sid, State: engine.SessionCollecting},
			ExpectedVersion: 99,
			CommandID:       "cmd-1",
			PayloadHash:     "hash-a",
			Result:          engine.CommandResult{CommandID: "cmd-1", Version: 1},
		}
		got, err := store.Commit(ctx, replay)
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

	t.Run("contract_idempotency_conflict", func(t *testing.T) {
		store, _ := openTestStore(t)
		defer store.Close()
		sid := engine.SessionID("sess-idem")
		if _, err := store.Commit(ctx, engine.Mutation{
			Session:         engine.SessionAggregate{ID: sid, State: engine.SessionCreated},
			ExpectedVersion: 0,
			CommandID:       "cmd-1",
			PayloadHash:     "hash-a",
			Result:          engine.CommandResult{CommandID: "cmd-1", Version: 1},
		}); err != nil {
			t.Fatal(err)
		}
		_, err := store.Commit(ctx, engine.Mutation{
			Session:         engine.SessionAggregate{ID: sid},
			ExpectedVersion: 1,
			CommandID:       "cmd-1",
			PayloadHash:     "hash-b",
			Result:          engine.CommandResult{CommandID: "cmd-1", Version: 2},
		})
		if !errors.Is(err, engine.ErrIdempotencyConflict) {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("version_conflict_does_not_overwrite", func(t *testing.T) {
		store, path := openTestStore(t)
		defer store.Close()
		sid := engine.SessionID("sess-ver")
		if _, err := store.Commit(ctx, engine.Mutation{
			Session:         engine.SessionAggregate{ID: sid, State: engine.SessionCreated},
			ExpectedVersion: 0,
			CommandID:       "cmd-1",
			PayloadHash:     "hash-a",
			Result:          engine.CommandResult{CommandID: "cmd-1", Version: 1},
		}); err != nil {
			t.Fatal(err)
		}
		_, err := store.Commit(ctx, engine.Mutation{
			Session:         engine.SessionAggregate{ID: sid, State: engine.SessionAnalyzing},
			ExpectedVersion: 0,
			CommandID:       "cmd-2",
			PayloadHash:     "hash-c",
			Result:          engine.CommandResult{CommandID: "cmd-2", Version: 2},
		})
		if !errors.Is(err, engine.ErrVersionConflict) {
			t.Fatalf("error = %v", err)
		}
		agg, _ := store.Load(ctx, sid)
		if agg.Version != 1 || agg.State != engine.SessionCreated {
			t.Fatalf("aggregate = %+v", agg)
		}
		db := openDBFile(t, path)
		defer db.Close()
		var cmdCount int
		if err := db.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM command_results WHERE session_id = ?`, string(sid)).Scan(&cmdCount); err != nil {
			t.Fatal(err)
		}
		if cmdCount != 1 {
			t.Fatalf("command rows = %d", cmdCount)
		}
	})

	t.Run("reopen_after_commit", func(t *testing.T) {
		store, path := openTestStore(t)
		sid := engine.SessionID("sess-reopen")
		if _, err := store.Commit(ctx, engine.Mutation{
			Session:         engine.SessionAggregate{ID: sid, State: engine.SessionCollecting},
			ExpectedVersion: 0,
			CommandID:       "cmd-1",
			PayloadHash:     "hash-a",
			Result:          engine.CommandResult{CommandID: "cmd-1", Version: 1},
		}); err != nil {
			t.Fatal(err)
		}
		if err := store.Close(); err != nil {
			t.Fatal(err)
		}
		reopened, err := sqlite.New(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		defer reopened.Close()
		agg, err := reopened.Load(ctx, sid)
		if err != nil {
			t.Fatal(err)
		}
		if agg.Version != 1 || agg.State != engine.SessionCollecting {
			t.Fatalf("aggregate = %+v", agg)
		}
	})

	t.Run("visits_survive_reopen", func(t *testing.T) {
		store, path := openTestStore(t)
		sid := engine.SessionID("sess-visits")
		snap := review.SnapshotRef{RepoID: "repo", BaseSHA: "base", HeadSHA: "head"}
		visit := engine.VisitRecord{
			NodeID: "pay", Lens: "behavior", Depth: "source", Kind: engine.VisitVisited,
			Projection: "after", Actor: engine.Actor{Kind: review.AuthorHuman, ID: "alice"}, Snapshot: snap,
		}
		if _, err := store.Commit(ctx, engine.Mutation{
			Session: engine.SessionAggregate{
				ID: sid, State: engine.SessionInReview, Snapshot: snap, Visits: []engine.VisitRecord{visit},
			},
			ExpectedVersion: 0,
			CommandID:       "visit-1",
			PayloadHash:     "hash-visit",
			Result:          engine.CommandResult{CommandID: "visit-1", Version: 1},
		}); err != nil {
			t.Fatal(err)
		}
		if err := store.Close(); err != nil {
			t.Fatal(err)
		}
		reopened, err := sqlite.New(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		defer reopened.Close()
		agg, err := reopened.Load(ctx, sid)
		if err != nil {
			t.Fatal(err)
		}
		if len(agg.Visits) != 1 || agg.Visits[0] != visit {
			t.Fatalf("visits = %+v", agg.Visits)
		}
	})

	t.Run("feedback_survive_reopen", func(t *testing.T) {
		store, path := openTestStore(t)
		sid := engine.SessionID("sess-feedback")
		snap := review.SnapshotRef{RepoID: "repo", BaseSHA: "base", HeadSHA: "head-sha"}
		fb := engine.FeedbackRecord{
			TargetID:         review.NodeID("claim-1"),
			Verdict:          engine.FeedbackIncorrect,
			Comment:          "wrong",
			Actor:            engine.Actor{Kind: review.AuthorHuman, ID: "alice"},
			Snapshot:         snap,
			CorrectionNodeID: review.NodeID("claim-1/fb-1"),
		}
		if _, err := store.Commit(ctx, engine.Mutation{
			Session: engine.SessionAggregate{
				ID: sid, State: engine.SessionInReview, Snapshot: snap, Feedback: []engine.FeedbackRecord{fb},
			},
			ExpectedVersion: 0,
			CommandID:       "fb-1",
			PayloadHash:     "hash-fb",
			Result:          engine.CommandResult{CommandID: "fb-1", Version: 1, ReanalysisRequested: true},
		}); err != nil {
			t.Fatal(err)
		}
		if err := store.Close(); err != nil {
			t.Fatal(err)
		}
		reopened, err := sqlite.New(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		defer reopened.Close()
		agg, err := reopened.Load(ctx, sid)
		if err != nil {
			t.Fatal(err)
		}
		if len(agg.Feedback) != 1 || agg.Feedback[0] != fb {
			t.Fatalf("feedback = %+v", agg.Feedback)
		}
	})

	t.Run("checkpoint_roundtrip", func(t *testing.T) {
		store, _ := openTestStore(t)
		defer store.Close()
		sid := engine.SessionID("sess-cp")
		if _, err := store.Commit(ctx, engine.Mutation{
			Session:         engine.SessionAggregate{ID: sid, State: engine.SessionCreated},
			ExpectedVersion: 0,
			CommandID:       "cmd-1",
			PayloadHash:     "hash-a",
			Result:          engine.CommandResult{CommandID: "cmd-1", Version: 1},
		}); err != nil {
			t.Fatal(err)
		}
		if err := store.SaveCheckpoint(ctx, sid, engine.Checkpoint{JobID: "job-1", Phase: "analyze"}); err != nil {
			t.Fatal(err)
		}
		list, err := store.ListInterrupted(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(list) != 1 || list[0].SessionID != sid || list[0].JobID != "job-1" {
			t.Fatalf("checkpoints = %+v", list)
		}
	})
}

func TestVisitsColumnOnLegacySchema(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "legacy.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(ctx, `
		CREATE TABLE schema_migrations (version INTEGER NOT NULL PRIMARY KEY);
		INSERT INTO schema_migrations (version) VALUES (1);
		CREATE TABLE sessions (
			id TEXT NOT NULL PRIMARY KEY,
			version INTEGER NOT NULL,
			state TEXT NOT NULL,
			snapshot_json BLOB NOT NULL,
			graph_json BLOB NOT NULL,
			decisions_json BLOB NOT NULL
		);
		CREATE TABLE command_results (
			session_id TEXT NOT NULL,
			command_id TEXT NOT NULL,
			payload_hash TEXT NOT NULL,
			result_command_id TEXT NOT NULL,
			result_version INTEGER NOT NULL,
			PRIMARY KEY (session_id, command_id)
		);
	`)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	store, err := sqlite.New(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	sid := engine.SessionID("sess-legacy")
	snap := review.SnapshotRef{RepoID: "repo", BaseSHA: "base", HeadSHA: "head"}
	visit := engine.VisitRecord{NodeID: "pay", Lens: "data", Depth: "source", Kind: engine.VisitVisited, Projection: "before", Snapshot: snap}
	if _, err := store.Commit(ctx, engine.Mutation{
		Session:         engine.SessionAggregate{ID: sid, State: engine.SessionCreated, Snapshot: snap, Visits: []engine.VisitRecord{visit}},
		ExpectedVersion: 0,
		CommandID:       "visit-legacy",
		PayloadHash:     "hash-legacy",
		Result:          engine.CommandResult{CommandID: "visit-legacy", Version: 1},
	}); err != nil {
		t.Fatal(err)
	}
	agg, err := store.Load(ctx, sid)
	if err != nil {
		t.Fatal(err)
	}
	if len(agg.Visits) != 1 || agg.Visits[0].Lens != "data" || agg.Visits[0].Depth != "source" {
		t.Fatalf("visits = %+v", agg.Visits)
	}
}

func openDBFile(t *testing.T, path string) *sql.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:%s?_pragma=foreign_keys(1)", path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	return db
}
