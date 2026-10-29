package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

const validCheckpointPrefix = "validated"

// ErrNoValidCheckpoint means the job has no validated checkpoint to resume from.
var ErrNoValidCheckpoint = errors.New("NO_VALID_CHECKPOINT")

// ErrResumeNotAllowed means the checkpoint does not contain enough data to resume.
var ErrResumeNotAllowed = errors.New("RESUME_NOT_ALLOWED")

// RecoveryReport lists checkpoints safe to resume after worker restart.
type RecoveryReport struct {
	Valid []Checkpoint
}

// AnalysisScheduler enqueues recovered analysis work.
type AnalysisScheduler interface {
	Enqueue(ctx context.Context, task AnalysisTask) (JobRef, error)
}

// Recover scans the checkpoint store for validated fragments saved before interrupt.
func Recover(ctx context.Context, store CheckpointStore) (RecoveryReport, error) {
	if store == nil {
		return RecoveryReport{}, errors.New("checkpoint store is required")
	}
	if err := ctx.Err(); err != nil {
		return RecoveryReport{}, err
	}
	all, err := store.ListInterrupted(ctx)
	if err != nil {
		return RecoveryReport{}, err
	}
	var valid []Checkpoint
	for _, cp := range all {
		if isValidCheckpoint(cp) {
			valid = append(valid, cp)
		}
	}
	return RecoveryReport{Valid: valid}, nil
}

// ResumeJob re-queues work from the validated checkpoint for id.
// It does not replay HTTP for attempts with unknown outcome; it starts a new enqueue only.
func ResumeJob(ctx context.Context, sched AnalysisScheduler, store CheckpointStore, id JobID) error {
	if sched == nil || store == nil {
		return errors.New("scheduler and checkpoint store are required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	cp, ok, err := latestValidCheckpoint(ctx, store, id)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNoValidCheckpoint
	}
	payload, ok := parseRecoveryPhase(cp.Phase)
	if !ok {
		return ErrResumeNotAllowed
	}
	_, err = sched.Enqueue(ctx, AnalysisTask{
		SessionID:  cp.SessionID,
		AnalysisID: payload.analysisID,
		AttemptID:  payload.attemptID,
	})
	return err
}

func latestValidCheckpoint(ctx context.Context, store CheckpointStore, id JobID) (Checkpoint, bool, error) {
	all, err := store.ListInterrupted(ctx)
	if err != nil {
		return Checkpoint{}, false, err
	}
	want := string(id)
	var latest Checkpoint
	found := false
	for _, cp := range all {
		if cp.JobID != want || !isValidCheckpoint(cp) {
			continue
		}
		latest = cp
		found = true
	}
	return latest, found, nil
}

func isValidCheckpoint(cp Checkpoint) bool {
	return strings.HasPrefix(cp.Phase, validCheckpointPrefix)
}

type recoveryPayload struct {
	analysisID string
	attemptID  string
}

func parseRecoveryPhase(phase string) (recoveryPayload, bool) {
	if !strings.HasPrefix(phase, validCheckpointPrefix) {
		return recoveryPayload{}, false
	}
	var out recoveryPayload
	for _, part := range strings.Split(phase, "|") {
		switch {
		case strings.HasPrefix(part, "analysis="):
			out.analysisID = strings.TrimPrefix(part, "analysis=")
		case strings.HasPrefix(part, "attempt="):
			out.attemptID = strings.TrimPrefix(part, "attempt=")
		}
	}
	if out.analysisID == "" || out.attemptID == "" {
		return recoveryPayload{}, false
	}
	return out, true
}

// FormatRecoveryPhase builds a validated checkpoint phase with resume metadata.
func FormatRecoveryPhase(base string, task AnalysisTask) string {
	if base == "" {
		base = validCheckpointPrefix
	}
	return fmt.Sprintf("%s|analysis=%s|attempt=%s", base, task.AnalysisID, task.AttemptID)
}
