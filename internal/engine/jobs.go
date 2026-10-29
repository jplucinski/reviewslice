package engine

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"

	"github.com/jedrz/changegraph/internal/analysis"
)

// ErrQueueFull means the scheduler queue reached its configured capacity.
var ErrQueueFull = errors.New("QUEUE_FULL")

// ErrJobNotFound means no job exists for the identifier.
var ErrJobNotFound = errors.New("JOB_NOT_FOUND")

// ErrResumeNotImplemented means ResumeJob awaits recovery policy from T34.
var ErrResumeNotImplemented = errors.New("RESUME_NOT_IMPLEMENTED")

// JobID identifies one scheduled analysis job.
type JobID string

// JobRef is the handle returned when a job is accepted.
type JobRef struct {
	ID JobID
}

// JobState follows CONTRACTS C10 job lifecycle values.
type JobState string

const (
	JobQueued      JobState = "QUEUED"
	JobRunning     JobState = "RUNNING"
	JobValidating  JobState = "VALIDATING"
	JobSucceeded   JobState = "SUCCEEDED"
	JobRetryWait   JobState = "RETRY_WAIT"
	JobFailed      JobState = "FAILED"
	JobCancelled   JobState = "CANCELLED"
	JobInterrupted JobState = "INTERRUPTED"
)

// Job is the public view of one analysis job.
type Job struct {
	ID         JobID
	SessionID  SessionID
	AnalysisID string
	State      JobState
}

// AnalysisTask is work submitted to the scheduler.
type AnalysisTask struct {
	SessionID  SessionID
	AnalysisID string
	AttemptID  string
	CommandID  string
}

// RequestAnalysisCommand enqueues async analysis for a session.
type RequestAnalysisCommand struct {
	CommandID  string
	SessionID  SessionID
	AnalysisID string
}

// AnalysisRunner executes one task using the injected ModelClient (ModelGate in production).
type AnalysisRunner interface {
	Run(ctx context.Context, task AnalysisTask) (analysis.ValidatedFragment, error)
}

// Service exposes job commands on top of the scheduler.
type Service struct {
	sched *Scheduler
}

// NewService binds a scheduler for command handlers.
func NewService(sched *Scheduler) *Service {
	return &Service{sched: sched}
}

// RequestAnalysis enqueues analysis and returns a job handle.
func (s *Service) RequestAnalysis(ctx context.Context, cmd RequestAnalysisCommand) (JobRef, error) {
	if s == nil || s.sched == nil {
		return JobRef{}, fmt.Errorf("scheduler is required")
	}
	if cmd.SessionID == "" || cmd.AnalysisID == "" {
		return JobRef{}, fmt.Errorf("session and analysis id are required")
	}
	attempt := cmd.CommandID
	if attempt == "" {
		attempt = string(nextJobCounter())
	}
	task := AnalysisTask{
		SessionID:  cmd.SessionID,
		AnalysisID: cmd.AnalysisID,
		AttemptID:  attempt,
		CommandID:  cmd.CommandID,
	}
	return s.sched.Enqueue(ctx, task)
}

// CancelJob stops future attempts for the job and does not undo confirmed checkpoints.
func (s *Service) CancelJob(ctx context.Context, id JobID) error {
	if s == nil || s.sched == nil {
		return fmt.Errorf("scheduler is required")
	}
	return s.sched.CancelJob(ctx, id)
}

// GetJob returns the current job state.
func (s *Service) GetJob(ctx context.Context, id JobID) (Job, error) {
	if s == nil || s.sched == nil {
		return Job{}, fmt.Errorf("scheduler is required")
	}
	return s.sched.GetJob(ctx, id)
}

// ResumeJob is implemented in T34 recovery policy.
func (s *Service) ResumeJob(context.Context, JobID) error {
	return ErrResumeNotImplemented
}

var jobCounter atomic.Uint64

func nextJobCounter() JobID {
	return JobID(fmt.Sprintf("job-%d", jobCounter.Add(1)))
}
