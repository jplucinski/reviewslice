package sqlite_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/jedrz/changegraph/internal/adapters/sqlite"
	"github.com/jedrz/changegraph/internal/analysis"
)

func budgetReq(budget, attempt string, amount int64) analysis.ReservationRequest {
	return analysis.ReservationRequest{
		BudgetID:      analysis.BudgetID(budget),
		AnalysisID:    "analysis-1",
		AttemptID:     attempt,
		LimitMicros:   100,
		AmountMicros:  amount,
		Model:         "model-a",
		TokenCeiling:  40,
		PriceSnapshot: "price-v1",
		PriceKnown:    true,
		HardCap:       true,
	}
}

func TestBudgetLedger(t *testing.T) {
	ctx := context.Background()

	t.Run("concurrent_reserve_one_accepted", func(t *testing.T) {
		store, _ := openTestStore(t)
		defer store.Close()
		var wg sync.WaitGroup
		start := make(chan struct{})
		errs := make([]error, 2)
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				<-start
				_, errs[i] = store.Reserve(ctx, budgetReq("b-conc", "attempt-"+string(rune('a'+i)), 70))
			}(i)
		}
		close(start)
		wg.Wait()
		accepted := 0
		for _, err := range errs {
			if err == nil {
				accepted++
				continue
			}
			if !errors.Is(err, analysis.ErrBudgetExceeded) {
				t.Fatalf("errs = %v", errs)
			}
		}
		if accepted != 1 {
			t.Fatalf("accepted = %d errs = %v", accepted, errs)
		}
		state, err := store.Get(ctx, "b-conc")
		if err != nil {
			t.Fatal(err)
		}
		if state.Limit != 100 || state.Spent != 0 || state.Reserved != 70 {
			t.Fatalf("state = %+v", state)
		}
	})

	t.Run("reopen_keeps_unknown_reservation", func(t *testing.T) {
		store, path := openTestStore(t)
		if _, err := store.Reserve(ctx, budgetReq("b-reopen", "a1", 70)); err != nil {
			t.Fatal(err)
		}
		if err := store.Settle(ctx, analysis.Settlement{
			BudgetID:  "b-reopen",
			AttemptID: "a1",
			Kind:      analysis.SettlementUnknown,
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
		state, err := reopened.Get(ctx, "b-reopen")
		if err != nil {
			t.Fatal(err)
		}
		if state.Reserved != 70 || state.Spent != 0 {
			t.Fatalf("state = %+v", state)
		}
	})

	t.Run("settle_twice_is_idempotent", func(t *testing.T) {
		store, _ := openTestStore(t)
		defer store.Close()
		if _, err := store.Reserve(ctx, budgetReq("b-settle", "a1", 70)); err != nil {
			t.Fatal(err)
		}
		settle := analysis.Settlement{
			BudgetID:     "b-settle",
			AttemptID:    "a1",
			Kind:         analysis.SettlementKnown,
			ActualMicros: 50,
		}
		if err := store.Settle(ctx, settle); err != nil {
			t.Fatal(err)
		}
		if err := store.Settle(ctx, settle); err != nil {
			t.Fatal(err)
		}
		state, err := store.Get(ctx, "b-settle")
		if err != nil {
			t.Fatal(err)
		}
		if state.Spent != 50 || state.Reserved != 0 {
			t.Fatalf("state = %+v", state)
		}
		if err := store.Settle(ctx, analysis.Settlement{
			BudgetID:     "b-settle",
			AttemptID:    "a1",
			Kind:         analysis.SettlementKnown,
			ActualMicros: 40,
		}); !errors.Is(err, analysis.ErrIdempotencyConflict) {
			t.Fatalf("second actual err = %v", err)
		}
		state, err = store.Get(ctx, "b-settle")
		if err != nil {
			t.Fatal(err)
		}
		if state.Spent != 50 || state.Reserved != 0 {
			t.Fatalf("state after conflict = %+v", state)
		}
	})

	t.Run("unknown_keeps_reserved", func(t *testing.T) {
		store, _ := openTestStore(t)
		defer store.Close()
		if _, err := store.Reserve(ctx, budgetReq("b-unk", "a1", 70)); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 2; i++ {
			if err := store.Settle(ctx, analysis.Settlement{
				BudgetID:  "b-unk",
				AttemptID: "a1",
				Kind:      analysis.SettlementUnknown,
			}); err != nil {
				t.Fatal(err)
			}
		}
		state, err := store.Get(ctx, "b-unk")
		if err != nil {
			t.Fatal(err)
		}
		if state.Reserved != 70 || state.Spent != 0 {
			t.Fatalf("state = %+v", state)
		}
	})

	t.Run("not_sent_releases_once", func(t *testing.T) {
		store, _ := openTestStore(t)
		defer store.Close()
		if _, err := store.Reserve(ctx, budgetReq("b-rel", "a1", 70)); err != nil {
			t.Fatal(err)
		}
		rel := analysis.Settlement{BudgetID: "b-rel", AttemptID: "a1", Kind: analysis.SettlementNotSent}
		if err := store.Settle(ctx, rel); err != nil {
			t.Fatal(err)
		}
		if err := store.Settle(ctx, rel); err != nil {
			t.Fatal(err)
		}
		state, err := store.Get(ctx, "b-rel")
		if err != nil {
			t.Fatal(err)
		}
		if state.Reserved != 0 || state.Spent != 0 {
			t.Fatalf("state = %+v", state)
		}
		if _, err := store.Reserve(ctx, budgetReq("b-rel", "a2", 70)); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("storage_failure_no_overcommit", func(t *testing.T) {
		store, path := openTestStore(t)
		if _, err := store.Reserve(ctx, budgetReq("b-fail", "a1", 40)); err != nil {
			t.Fatal(err)
		}
		if err := store.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := store.Reserve(ctx, budgetReq("b-fail", "a2", 40)); err == nil {
			t.Fatal("expected storage error")
		}
		reopened, err := sqlite.New(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		defer reopened.Close()
		state, err := reopened.Get(ctx, "b-fail")
		if err != nil {
			t.Fatal(err)
		}
		if state.Reserved != 40 || state.Spent != 0 || state.Limit != 100 {
			t.Fatalf("state = %+v", state)
		}
	})

	t.Run("replay_same_payload", func(t *testing.T) {
		store, _ := openTestStore(t)
		defer store.Close()
		req := budgetReq("b-replay", "a1", 70)
		first, err := store.Reserve(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		second, err := store.Reserve(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		if first != second {
			t.Fatalf("first = %+v second = %+v", first, second)
		}
		state, err := store.Get(ctx, "b-replay")
		if err != nil {
			t.Fatal(err)
		}
		if state.Reserved != 70 {
			t.Fatalf("state = %+v", state)
		}
	})

	t.Run("replay_different_payload", func(t *testing.T) {
		store, _ := openTestStore(t)
		defer store.Close()
		if _, err := store.Reserve(ctx, budgetReq("b-conflict", "a1", 40)); err != nil {
			t.Fatal(err)
		}
		_, err := store.Reserve(ctx, budgetReq("b-conflict", "a1", 50))
		if !errors.Is(err, analysis.ErrIdempotencyConflict) {
			t.Fatalf("err = %v", err)
		}
		state, err := store.Get(ctx, "b-conflict")
		if err != nil {
			t.Fatal(err)
		}
		if state.Reserved != 40 {
			t.Fatalf("state = %+v", state)
		}
	})

	t.Run("hard_cap_unknown_price", func(t *testing.T) {
		store, _ := openTestStore(t)
		defer store.Close()
		req := budgetReq("b-price", "a1", 70)
		req.PriceKnown = false
		req.PriceSnapshot = ""
		if _, err := store.Reserve(ctx, req); !errors.Is(err, analysis.ErrPricingUnavailable) {
			t.Fatalf("err = %v", err)
		}
		_, err := store.Get(ctx, "b-price")
		if !errors.Is(err, analysis.ErrBudgetNotFound) {
			t.Fatalf("get err = %v", err)
		}
	})

	t.Run("pricing_mismatch_blocks", func(t *testing.T) {
		store, _ := openTestStore(t)
		defer store.Close()
		if _, err := store.Reserve(ctx, budgetReq("b-mis", "a1", 40)); err != nil {
			t.Fatal(err)
		}
		if err := store.Settle(ctx, analysis.Settlement{
			BudgetID:     "b-mis",
			AttemptID:    "a1",
			Kind:         analysis.SettlementKnown,
			ActualMicros: 80,
		}); err != nil {
			t.Fatal(err)
		}
		state, err := store.Get(ctx, "b-mis")
		if err != nil {
			t.Fatal(err)
		}
		if state.Spent != 80 || state.Reserved != 0 {
			t.Fatalf("state = %+v", state)
		}
		if _, err := store.Reserve(ctx, budgetReq("b-mis", "a2", 10)); !errors.Is(err, analysis.ErrPricingMismatch) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("cancel_does_not_release", func(t *testing.T) {
		store, _ := openTestStore(t)
		defer store.Close()
		if _, err := store.Reserve(ctx, budgetReq("b-cancel", "a1", 70)); err != nil {
			t.Fatal(err)
		}
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		err := store.Settle(cancelled, analysis.Settlement{
			BudgetID:  "b-cancel",
			AttemptID: "a1",
			Kind:      analysis.SettlementNotSent,
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v", err)
		}
		state, err := store.Get(ctx, "b-cancel")
		if err != nil {
			t.Fatal(err)
		}
		if state.Reserved != 70 || state.Spent != 0 {
			t.Fatalf("state = %+v", state)
		}
	})
}
