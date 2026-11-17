package engine_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jedrz/changegraph/internal/analysis"
	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
)

func TestSchedule(t *testing.T) {
	ctx := context.Background()

	t.Run("success_flow_and_checkpoint", func(t *testing.T) {
		checkpoints := engine.NewMemoryCheckpointStore()
		runner := gateFragmentRunner(t, 100)
		sched := newTestScheduler(t, runner, checkpoints, 4, 2)
		runCtx, cancelRun := context.WithCancel(ctx)
		defer cancelRun()
		go sched.Run(runCtx)

		ref, err := sched.Enqueue(ctx, analysisTask("sess-1", "an-1", "a1"))
		if err != nil {
			t.Fatal(err)
		}
		waitForJobState(t, sched, ref.ID, engine.JobSucceeded)
		cps, err := checkpoints.ListInterrupted(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(cps) != 1 || cps[0].JobID != string(ref.ID) {
			t.Fatalf("checkpoints = %+v", cps)
		}
	})

	t.Run("queue_limit", func(t *testing.T) {
		block := make(chan struct{})
		runner := blockingRunner(block)
		sched := newTestScheduler(t, runner, engine.NewMemoryCheckpointStore(), 2, 1)
		runCtx, cancelRun := context.WithCancel(ctx)
		defer cancelRun()
		go sched.Run(runCtx)

		if _, err := sched.Enqueue(ctx, analysisTask("s", "an-a", "a1")); err != nil {
			t.Fatal(err)
		}
		if _, err := sched.Enqueue(ctx, analysisTask("s", "an-b", "a2")); err != nil {
			t.Fatal(err)
		}
		if _, err := sched.Enqueue(ctx, analysisTask("s", "an-c", "a3")); !errors.Is(err, engine.ErrQueueFull) {
			t.Fatalf("err = %v", err)
		}
		close(block)
	})

	t.Run("worker_pool_serializes_running", func(t *testing.T) {
		var running atomic.Int32
		var maxRunning atomic.Int32
		runner := countingRunner(&running, &maxRunning, 30*time.Millisecond)
		sched := newTestScheduler(t, runner, engine.NewMemoryCheckpointStore(), 4, 1)
		runCtx, cancelRun := context.WithCancel(ctx)
		defer cancelRun()
		go sched.Run(runCtx)

		for i := 0; i < 3; i++ {
			if _, err := sched.Enqueue(ctx, analysisTask("s", "an", attempt(i))); err != nil {
				t.Fatal(err)
			}
		}
		time.Sleep(200 * time.Millisecond)
		if maxRunning.Load() != 1 {
			t.Fatalf("max running = %d", maxRunning.Load())
		}
	})

	t.Run("shared_ledger_via_model_gate", func(t *testing.T) {
		ledger := newTestLedger()
		quote := testQuote(70)
		inner := &recordingClient{}
		gate := analysis.NewModelGate(inner, ledger, quoteSource{quote}, analysis.DefaultOutgoingPolicy()).(*analysis.ModelGate)
		gate.LimitMicros = 100
		runner := gateFragmentRunnerWithClient(t, gate)
		sched := newTestScheduler(t, runner, engine.NewMemoryCheckpointStore(), 4, 2)
		runCtx, cancelRun := context.WithCancel(ctx)
		defer cancelRun()
		go sched.Run(runCtx)

		ref1, err := sched.Enqueue(ctx, analysisTask("s", "an-shared", "try-1"))
		if err != nil {
			t.Fatal(err)
		}
		ref2, err := sched.Enqueue(ctx, analysisTask("s", "an-shared", "try-2"))
		if err != nil {
			t.Fatal(err)
		}
		waitForTerminal(t, sched, ref1.ID)
		waitForTerminal(t, sched, ref2.ID)
		job1, err := sched.GetJob(ctx, ref1.ID)
		if err != nil {
			t.Fatal(err)
		}
		job2, err := sched.GetJob(ctx, ref2.ID)
		if err != nil {
			t.Fatal(err)
		}
		succeeded := 0
		for _, job := range []engine.Job{job1, job2} {
			switch job.State {
			case engine.JobSucceeded:
				succeeded++
			case engine.JobFailed:
			default:
				t.Fatalf("job %s state = %s", job.ID, job.State)
			}
		}
		if succeeded != 1 {
			t.Fatalf("succeeded = %d, want 1 (%s %s)", succeeded, job1.State, job2.State)
		}
		if inner.calls.Load() != 1 {
			t.Fatalf("http calls = %d", inner.calls.Load())
		}
		state, err := ledger.Get(ctx, "an-shared")
		if err != nil {
			t.Fatal(err)
		}
		if state.Reserved != 0 || state.Spent == 0 {
			t.Fatalf("ledger = %+v", state)
		}
	})

	t.Run("no_checkpoint_when_runner_fails", func(t *testing.T) {
		checkpoints := engine.NewMemoryCheckpointStore()
		runner := analysisRunnerFunc(func(context.Context, engine.AnalysisTask) (analysis.ValidatedFragment, error) {
			return analysis.ValidatedFragment{}, errors.New("invalid fragment")
		})
		sched := newTestScheduler(t, runner, checkpoints, 2, 1)
		runCtx, cancelRun := context.WithCancel(ctx)
		defer cancelRun()
		go sched.Run(runCtx)

		ref, err := sched.Enqueue(ctx, analysisTask("s", "an-fail", "a1"))
		if err != nil {
			t.Fatal(err)
		}
		waitForJobState(t, sched, ref.ID, engine.JobFailed)
		cps, _ := checkpoints.ListInterrupted(ctx)
		if len(cps) != 0 {
			t.Fatalf("checkpoints = %+v", cps)
		}
	})

	t.Run("cancel_keeps_checkpoint", func(t *testing.T) {
		checkpoints := engine.NewMemoryCheckpointStore()
		block := make(chan struct{})
		runner := selectiveBlockingRunner(block, "cancel-block")
		sched := newTestScheduler(t, runner, checkpoints, 2, 1)
		svc := engine.NewService(sched)
		runCtx, cancelRun := context.WithCancel(ctx)
		defer cancelRun()
		go sched.Run(runCtx)

		doneRef, err := sched.Enqueue(ctx, analysisTask("s", "an-done", "done"))
		if err != nil {
			t.Fatal(err)
		}
		waitForJobState(t, sched, doneRef.ID, engine.JobSucceeded)

		ref, err := svc.RequestAnalysis(ctx, engine.RequestAnalysisCommand{
			SessionID:  "s",
			AnalysisID: "an-cancel",
			CommandID:  "cancel-block",
		})
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(30 * time.Millisecond)
		if err := svc.CancelJob(ctx, ref.ID); err != nil {
			t.Fatal(err)
		}
		close(block)
		waitForJobState(t, sched, ref.ID, engine.JobCancelled)
		cps, err := checkpoints.ListInterrupted(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(cps) != 1 || cps[0].JobID != string(doneRef.ID) {
			t.Fatalf("checkpoints = %+v", cps)
		}
	})

	t.Run("shutdown_on_context_cancel", func(t *testing.T) {
		block := make(chan struct{})
		runner := blockingRunner(block)
		sched := newTestScheduler(t, runner, engine.NewMemoryCheckpointStore(), 2, 1)
		runCtx, cancelRun := context.WithCancel(ctx)
		go func() {
			_ = sched.Run(runCtx)
		}()
		if _, err := sched.Enqueue(ctx, analysisTask("s", "an-block", "a1")); err != nil {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
		cancelRun()
		time.Sleep(50 * time.Millisecond)
		close(block)
	})

	t.Run("enqueue_respects_context", func(t *testing.T) {
		sched := newTestScheduler(t, gateFragmentRunner(t, 100), engine.NewMemoryCheckpointStore(), 2, 1)
		cancelCtx, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := sched.Enqueue(cancelCtx, analysisTask("s", "an", "a1")); !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v", err)
		}
	})
}

func newTestScheduler(t *testing.T, runner engine.AnalysisRunner, checkpoints engine.CheckpointStore, queue, workers int) *engine.Scheduler {
	t.Helper()
	sched, err := engine.NewScheduler(engine.SchedulerOptions{
		MaxQueue:    queue,
		MaxWorkers:  workers,
		Runner:      runner,
		Checkpoints: checkpoints,
	})
	if err != nil {
		t.Fatal(err)
	}
	return sched
}

func analysisTask(session, analysisID, attempt string) engine.AnalysisTask {
	return engine.AnalysisTask{
		SessionID:  engine.SessionID(session),
		AnalysisID: analysisID,
		AttemptID:  attempt,
	}
}

func attempt(i int) string {
	return "attempt-" + string(rune('a'+i))
}

func waitForTerminal(t *testing.T, sched *engine.Scheduler, id engine.JobID) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		job, err := sched.GetJob(context.Background(), id)
		if err == nil && (job.State == engine.JobSucceeded || job.State == engine.JobFailed) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	job, _ := sched.GetJob(context.Background(), id)
	t.Fatalf("job %s state = %s, want a terminal state", id, job.State)
}

func waitForJobState(t *testing.T, sched *engine.Scheduler, id engine.JobID, want engine.JobState) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		job, err := sched.GetJob(context.Background(), id)
		if err == nil && job.State == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	job, _ := sched.GetJob(context.Background(), id)
	t.Fatalf("job %s state = %s, want %s", id, job.State, want)
}

type analysisRunnerFunc func(context.Context, engine.AnalysisTask) (analysis.ValidatedFragment, error)

func (f analysisRunnerFunc) Run(ctx context.Context, task engine.AnalysisTask) (analysis.ValidatedFragment, error) {
	return f(ctx, task)
}

func gateFragmentRunner(t *testing.T, limit int64) engine.AnalysisRunner {
	t.Helper()
	ledger := newTestLedger()
	gate := analysis.NewModelGate(&recordingClient{}, ledger, quoteSource{testQuote(20)}, analysis.DefaultOutgoingPolicy()).(*analysis.ModelGate)
	gate.LimitMicros = limit
	return gateFragmentRunnerWithClient(t, gate)
}

func gateFragmentRunnerWithClient(t *testing.T, client analysis.ModelClient) engine.AnalysisRunner {
	t.Helper()
	return analysisRunnerFunc(func(ctx context.Context, task engine.AnalysisTask) (analysis.ValidatedFragment, error) {
		_, err := client.Analyze(ctx, analysis.Request{
			AnalysisID: task.AnalysisID,
			AttemptID:  task.AttemptID,
			Model:      "model-a",
			MaxTokens:  20,
			Messages:   []analysis.Message{{Role: "user", Content: "run"}},
		})
		if err != nil {
			return analysis.ValidatedFragment{}, err
		}
		return validFragment(), nil
	})
}

func validFragment() analysis.ValidatedFragment {
	snap := review.SnapshotRef{RepoID: "repo", BaseSHA: "base", HeadSHA: "head"}
	return analysis.ValidatedFragment{Graph: review.Graph{
		SchemaVersion: source.SchemaVersion,
		Snapshot:      snap,
	}}
}

func blockingRunner(block <-chan struct{}) engine.AnalysisRunner {
	return selectiveBlockingRunner(block, "")
}

func selectiveBlockingRunner(block <-chan struct{}, onlyAttempt string) engine.AnalysisRunner {
	return analysisRunnerFunc(func(ctx context.Context, task engine.AnalysisTask) (analysis.ValidatedFragment, error) {
		if onlyAttempt != "" && task.AttemptID != onlyAttempt {
			return validFragment(), nil
		}
		select {
		case <-ctx.Done():
			return analysis.ValidatedFragment{}, ctx.Err()
		case <-block:
			return validFragment(), nil
		}
	})
}

func countingRunner(running, maxRunning *atomic.Int32, delay time.Duration) engine.AnalysisRunner {
	var mu sync.Mutex
	return analysisRunnerFunc(func(ctx context.Context, task engine.AnalysisTask) (analysis.ValidatedFragment, error) {
		cur := running.Add(1)
		mu.Lock()
		if cur > maxRunning.Load() {
			maxRunning.Store(cur)
		}
		mu.Unlock()
		defer running.Add(-1)
		select {
		case <-ctx.Done():
			return analysis.ValidatedFragment{}, ctx.Err()
		case <-time.After(delay):
			return validFragment(), nil
		}
	})
}

type recordingClient struct{ calls atomic.Int32 }

func (c *recordingClient) Analyze(context.Context, analysis.Request) (analysis.Response, error) {
	c.calls.Add(1)
	return analysis.Response{Content: "ok", Cost: analysis.Cost{Amount: "0.000050", Known: true}}, nil
}

type quoteSource struct{ q analysis.PriceQuote }

func (s quoteSource) Quote(context.Context, analysis.Request) (analysis.PriceQuote, error) {
	return s.q, nil
}

func testQuote(upper int64) analysis.PriceQuote {
	return analysis.PriceQuote{
		PricingVersion:  "price-v1",
		Model:           "model-a",
		ProviderScope:   []string{"model-a"},
		ValidUntil:      time.Now().Add(time.Hour),
		InputCeiling:    100,
		OutputCeiling:   40,
		UpperCostMicros: upper,
	}
}

type testLedger struct {
	mu       sync.Mutex
	state    analysis.BudgetState
	exists   bool
	attempts map[string]testHold
}

type testHold struct {
	amount int64
	status string
	actual int64
}

func newTestLedger() *testLedger {
	return &testLedger{attempts: map[string]testHold{}}
}

func (m *testLedger) Reserve(_ context.Context, req analysis.ReservationRequest) (analysis.Reservation, error) {
	if req.HardCap && !req.PriceKnown {
		return analysis.Reservation{}, analysis.ErrPricingUnavailable
	}
	if req.LimitMicros <= 0 || req.AmountMicros <= 0 || req.AttemptID == "" {
		return analysis.Reservation{}, analysis.ErrInvalidReservation
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.exists {
		m.exists = true
		m.state.Limit = req.LimitMicros
	} else if m.state.Limit != req.LimitMicros {
		return analysis.Reservation{}, analysis.ErrInvalidReservation
	}
	if hold, ok := m.attempts[req.AttemptID]; ok {
		if hold.amount != req.AmountMicros {
			return analysis.Reservation{}, analysis.ErrIdempotencyConflict
		}
		return testReservation(req), nil
	}
	if m.state.Spent+m.state.Reserved+req.AmountMicros > m.state.Limit {
		return analysis.Reservation{}, analysis.ErrBudgetExceeded
	}
	m.state.Reserved += req.AmountMicros
	m.attempts[req.AttemptID] = testHold{amount: req.AmountMicros, status: "reserved"}
	return testReservation(req), nil
}

func (m *testLedger) Settle(_ context.Context, result analysis.Settlement) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	hold, ok := m.attempts[result.AttemptID]
	if !ok {
		return analysis.ErrReservationNotFound
	}
	switch result.Kind {
	case analysis.SettlementUnknown:
		return nil
	case analysis.SettlementKnown:
		m.state.Reserved -= hold.amount
		m.state.Spent += result.ActualMicros
		hold.status = "settled"
		hold.actual = result.ActualMicros
	default:
		return analysis.ErrInvalidReservation
	}
	m.attempts[result.AttemptID] = hold
	return nil
}

func (m *testLedger) Get(_ context.Context, id analysis.BudgetID) (analysis.BudgetState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.exists || id == "" {
		return analysis.BudgetState{}, analysis.ErrBudgetNotFound
	}
	return m.state, nil
}

func testReservation(req analysis.ReservationRequest) analysis.Reservation {
	return analysis.Reservation{
		BudgetID:      req.BudgetID,
		AnalysisID:    req.AnalysisID,
		AttemptID:     req.AttemptID,
		AmountMicros:  req.AmountMicros,
		Model:         req.Model,
		TokenCeiling:  req.TokenCeiling,
		PriceSnapshot: req.PriceSnapshot,
	}
}
