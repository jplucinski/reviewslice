package engine

import (
	"context"
	"fmt"
	"sync"

	"github.com/jedrz/changegraph/internal/analysis"
)

// SchedulerOptions configures queue depth and worker pool size.
type SchedulerOptions struct {
	MaxQueue    int
	MaxWorkers  int
	Runner      AnalysisRunner
	Checkpoints CheckpointStore
}

// Scheduler runs analysis jobs with bounded queue and worker pool.
type Scheduler struct {
	maxQueue    int
	maxWorkers  int
	runner      AnalysisRunner
	checkpoints CheckpointStore

	mu    sync.RWMutex
	jobs  map[JobID]*jobRecord
	queue chan JobID

	runMu sync.Mutex
	runWg sync.WaitGroup
}

type jobRecord struct {
	id         JobID
	task       AnalysisTask
	state      JobState
	jobCtx     context.Context
	cancel     context.CancelFunc
	checkpoint bool
}

// NewScheduler builds a scheduler. MaxQueue and MaxWorkers must be positive.
func NewScheduler(opt SchedulerOptions) (*Scheduler, error) {
	if opt.Runner == nil {
		return nil, fmt.Errorf("analysis runner is required")
	}
	if opt.MaxQueue <= 0 || opt.MaxWorkers <= 0 {
		return nil, fmt.Errorf("max queue and max workers must be positive")
	}
	return &Scheduler{
		maxQueue:    opt.MaxQueue,
		maxWorkers:  opt.MaxWorkers,
		runner:      opt.Runner,
		checkpoints: opt.Checkpoints,
		jobs:        make(map[JobID]*jobRecord),
		queue:       make(chan JobID, opt.MaxQueue),
	}, nil
}

// Enqueue adds a task when queue capacity allows.
func (s *Scheduler) Enqueue(ctx context.Context, task AnalysisTask) (JobRef, error) {
	if err := ctx.Err(); err != nil {
		return JobRef{}, err
	}
	id := nextJobCounter()
	if task.AttemptID == "" {
		task.AttemptID = string(id)
	}
	rec := &jobRecord{
		id:    id,
		task:  task,
		state: JobQueued,
	}
	s.mu.Lock()
	s.jobs[id] = rec
	s.mu.Unlock()
	select {
	case <-ctx.Done():
		s.mu.Lock()
		delete(s.jobs, id)
		s.mu.Unlock()
		return JobRef{}, ctx.Err()
	case s.queue <- id:
		return JobRef{ID: id}, nil
	default:
		s.mu.Lock()
		delete(s.jobs, id)
		s.mu.Unlock()
		return JobRef{}, ErrQueueFull
	}
}

// Run executes queued jobs until ctx is cancelled, then waits for in-flight work.
func (s *Scheduler) Run(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.runMu.Lock()
	defer s.runMu.Unlock()

	workerCtx, stopWorkers := context.WithCancel(ctx)
	defer stopWorkers()

	for i := 0; i < s.maxWorkers; i++ {
		s.runWg.Add(1)
		go func() {
			defer s.runWg.Done()
			for {
				select {
				case <-workerCtx.Done():
					return
				case id, ok := <-s.queue:
					if !ok {
						return
					}
					s.execute(workerCtx, id)
				}
			}
		}()
	}

	<-ctx.Done()
	stopWorkers()
	s.runWg.Wait()
	return ctx.Err()
}

func (s *Scheduler) execute(parent context.Context, id JobID) {
	rec := s.getRecord(id)
	if rec == nil {
		return
	}
	if rec.state == JobCancelled {
		return
	}
	jobCtx, cancel := context.WithCancel(parent)
	s.mu.Lock()
	rec.jobCtx = jobCtx
	rec.cancel = cancel
	s.mu.Unlock()
	s.setState(id, JobRunning)

	fragment, err := s.runner.Run(jobCtx, rec.task)
	if s.jobState(id) == JobCancelled {
		return
	}
	if err != nil {
		if jobCtx.Err() != nil || parent.Err() != nil {
			s.setState(id, JobInterrupted)
		} else {
			s.setState(id, JobFailed)
		}
		return
	}

	s.setState(id, JobValidating)
	if s.checkpoints != nil {
		cp := Checkpoint{
			SessionID: rec.task.SessionID,
			JobID:     string(id),
			Phase:     FormatRecoveryPhase(checkpointPhase(fragment), rec.task),
		}
		if err := s.checkpoints.SaveCheckpoint(jobCtx, rec.task.SessionID, cp); err == nil {
			s.mu.Lock()
			if r := s.jobs[id]; r != nil {
				r.checkpoint = true
			}
			s.mu.Unlock()
		}
	}
	if s.jobState(id) == JobCancelled {
		return
	}
	s.setState(id, JobSucceeded)
}

func (s *Scheduler) jobState(id JobID) JobState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if rec, ok := s.jobs[id]; ok {
		return rec.state
	}
	return JobFailed
}

func checkpointPhase(fragment analysis.ValidatedFragment) string {
	if fragment.Graph.SchemaVersion != "" {
		return "validated:" + fragment.Graph.SchemaVersion
	}
	return "validated"
}

// CancelJob cancels queued or running work without removing stored checkpoints.
func (s *Scheduler) CancelJob(ctx context.Context, id JobID) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	rec, ok := s.jobs[id]
	if !ok {
		s.mu.Unlock()
		return ErrJobNotFound
	}
	switch rec.state {
	case JobSucceeded, JobFailed, JobCancelled, JobInterrupted:
		s.mu.Unlock()
		return nil
	}
	rec.state = JobCancelled
	cancel := rec.cancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return nil
}

// GetJob returns the latest state for id.
func (s *Scheduler) GetJob(ctx context.Context, id JobID) (Job, error) {
	if err := ctx.Err(); err != nil {
		return Job{}, err
	}
	s.mu.RLock()
	rec, ok := s.jobs[id]
	if !ok {
		s.mu.RUnlock()
		return Job{}, ErrJobNotFound
	}
	job := Job{
		ID:         rec.id,
		SessionID:  rec.task.SessionID,
		AnalysisID: rec.task.AnalysisID,
		State:      rec.state,
	}
	s.mu.RUnlock()
	return job, nil
}

func (s *Scheduler) getRecord(id JobID) *jobRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.jobs[id]
}

func (s *Scheduler) setState(id JobID, state JobState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if rec, ok := s.jobs[id]; ok && rec.state != JobCancelled {
		rec.state = state
	}
}

// CheckpointStore returns the checkpoint persistence used by the scheduler.
func (s *Scheduler) CheckpointStore() CheckpointStore {
	return s.checkpoints
}
