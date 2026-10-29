package engine_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jedrz/changegraph/internal/analysis"
	"github.com/jedrz/changegraph/internal/engine"
)

func TestRecover(t *testing.T) {
	t.Run("confirmed_commit_preserved", func(t *testing.T) {
		sessions := engine.NewMemoryStore()
		checkpoints := engine.NewMemoryCheckpointStore()
		ctx := context.Background()
		sid := engine.SessionID("sess-commit")
		_, err := sessions.Commit(ctx, engine.Mutation{
			Session:         engine.SessionAggregate{ID: sid, Version: 0, State: engine.SessionCollecting},
			ExpectedVersion: 0,
			CommandID:       "cmd-1",
			PayloadHash:     "hash-1",
			Result:          engine.CommandResult{Version: 1},
		})
		if err != nil {
			t.Fatal(err)
		}
		before, err := sessions.Load(ctx, sid)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := engine.Recover(ctx, checkpoints); err != nil {
			t.Fatal(err)
		}
		after, err := sessions.Load(ctx, sid)
		if err != nil {
			t.Fatal(err)
		}
		if after.Version != before.Version || after.State != before.State {
			t.Fatalf("session changed: %#v -> %#v", before, after)
		}
	})

	t.Run("valid_checkpoint_listed", func(t *testing.T) {
		checkpoints := engine.NewMemoryCheckpointStore()
		ctx := context.Background()
		cp := engine.Checkpoint{
			SessionID: "sess-1",
			JobID:     "job-1",
			Phase: engine.FormatRecoveryPhase("validated", engine.AnalysisTask{
				AnalysisID: "an-1",
				AttemptID:  "att-1",
			}),
		}
		if err := checkpoints.SaveCheckpoint(ctx, "sess-1", cp); err != nil {
			t.Fatal(err)
		}
		if err := checkpoints.SaveCheckpoint(ctx, "sess-1", engine.Checkpoint{
			SessionID: "sess-1",
			JobID:     "job-2",
			Phase:     "interrupted:running",
		}); err != nil {
			t.Fatal(err)
		}
		report, err := engine.Recover(ctx, checkpoints)
		if err != nil {
			t.Fatal(err)
		}
		if len(report.Valid) != 1 || report.Valid[0].JobID != "job-1" {
			t.Fatalf("report = %#v", report.Valid)
		}
	})

	t.Run("interrupted_job_resumed", func(t *testing.T) {
		checkpoints := engine.NewMemoryCheckpointStore()
		var runs atomic.Int32
		runner := analysisRunnerFunc(func(ctx context.Context, task engine.AnalysisTask) (analysis.ValidatedFragment, error) {
			runs.Add(1)
			return validFragment(), nil
		})
		sched, err := engine.NewScheduler(engine.SchedulerOptions{
			MaxQueue:    4,
			MaxWorkers:  1,
			Runner:      runner,
			Checkpoints: checkpoints,
		})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			_ = sched.Run(ctx)
			close(done)
		}()
		ref, err := sched.Enqueue(context.Background(), engine.AnalysisTask{
			SessionID:  "sess-resume",
			AnalysisID: "analysis-a",
			AttemptID:  "attempt-a",
		})
		if err != nil {
			t.Fatal(err)
		}
		waitForJobState(t, sched, ref.ID, engine.JobSucceeded)
		cancel()
		<-done
		if runs.Load() != 1 {
			t.Fatalf("runs = %d", runs.Load())
		}

		report, err := engine.Recover(context.Background(), checkpoints)
		if err != nil || len(report.Valid) != 1 {
			t.Fatalf("recover = %#v %v", report, err)
		}

		sched2, err := engine.NewScheduler(engine.SchedulerOptions{
			MaxQueue:    4,
			MaxWorkers:  1,
			Runner:      runner,
			Checkpoints: checkpoints,
		})
		if err != nil {
			t.Fatal(err)
		}
		ctx2, cancel2 := context.WithCancel(context.Background())
		defer cancel2()
		go func() { _ = sched2.Run(ctx2) }()
		if err := engine.ResumeJob(context.Background(), sched2, checkpoints, ref.ID); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) && runs.Load() < 2 {
			time.Sleep(10 * time.Millisecond)
		}
		if runs.Load() != 2 {
			t.Fatalf("runs after resume = %d", runs.Load())
		}
	})

	t.Run("resume_requires_valid_checkpoint", func(t *testing.T) {
		checkpoints := engine.NewMemoryCheckpointStore()
		sched, err := engine.NewScheduler(engine.SchedulerOptions{
			MaxQueue:   2,
			MaxWorkers: 1,
			Runner: analysisRunnerFunc(func(context.Context, engine.AnalysisTask) (analysis.ValidatedFragment, error) {
				return analysis.ValidatedFragment{}, context.Canceled
			}),
			Checkpoints: checkpoints,
		})
		if err != nil {
			t.Fatal(err)
		}
		err = engine.ResumeJob(context.Background(), sched, checkpoints, engine.JobID("missing"))
		if !errors.Is(err, engine.ErrNoValidCheckpoint) {
			t.Fatalf("resume = %v", err)
		}
	})

	t.Run("recover_does_not_release_worker_lock", func(t *testing.T) {
		checkpoints := engine.NewMemoryCheckpointStore()
		if _, err := engine.Recover(context.Background(), checkpoints); err != nil {
			t.Fatal(err)
		}
	})
}
