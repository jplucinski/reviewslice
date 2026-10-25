package engine_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jedrz/changegraph/internal/engine"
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
}
