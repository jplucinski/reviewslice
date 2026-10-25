package engine

import (
	"context"
	"errors"
	"sync"
)

// ErrVersionConflict means expectedVersion did not match the stored aggregate.
var ErrVersionConflict = errors.New("VERSION_CONFLICT")

// ErrIdempotencyConflict means the same command ID was reused with a different payload hash.
var ErrIdempotencyConflict = errors.New("IDEMPOTENCY_CONFLICT")

// SessionStore persists session aggregates with idempotent command commits.
type SessionStore interface {
	Commit(ctx context.Context, mutation Mutation) (CommandResult, error)
	Load(ctx context.Context, id SessionID) (SessionAggregate, error)
}

// CheckpointStore persists interrupted analysis checkpoints.
type CheckpointStore interface {
	SaveCheckpoint(ctx context.Context, id SessionID, checkpoint Checkpoint) error
	ListInterrupted(ctx context.Context) ([]Checkpoint, error)
}

type commandRecord struct {
	payloadHash string
	result      CommandResult
}

type sessionRecord struct {
	aggregate SessionAggregate
	commands  map[string]commandRecord
}

// MemoryStore is an in-memory SessionStore for contract tests and local harnesses.
type MemoryStore struct {
	mu       sync.Mutex
	sessions map[SessionID]*sessionRecord
}

// NewMemoryStore builds an empty in-memory store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{sessions: make(map[SessionID]*sessionRecord)}
}

// Commit applies mutation guards and stores the aggregate atomically.
func (s *MemoryStore) Commit(ctx context.Context, mutation Mutation) (CommandResult, error) {
	if err := ctx.Err(); err != nil {
		return CommandResult{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return commitRecord(s.sessions, mutation)
}

// Load returns the latest aggregate for a session.
func (s *MemoryStore) Load(ctx context.Context, id SessionID) (SessionAggregate, error) {
	if err := ctx.Err(); err != nil {
		return SessionAggregate{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.sessions[id]
	if !ok {
		return SessionAggregate{ID: id}, nil
	}
	return rec.aggregate, nil
}

func commitRecord(sessions map[SessionID]*sessionRecord, mutation Mutation) (CommandResult, error) {
	id := mutation.Session.ID
	if id == "" {
		return CommandResult{}, errors.New("session id is required")
	}
	if mutation.CommandID == "" {
		return CommandResult{}, errors.New("command id is required")
	}
	rec := sessions[id]
	if rec == nil {
		rec = &sessionRecord{commands: make(map[string]commandRecord)}
		sessions[id] = rec
	}
	if prev, ok := rec.commands[mutation.CommandID]; ok {
		if prev.payloadHash != mutation.PayloadHash {
			return CommandResult{}, ErrIdempotencyConflict
		}
		return prev.result, nil
	}
	current := rec.aggregate.Version
	if mutation.ExpectedVersion != current {
		return CommandResult{}, ErrVersionConflict
	}
	next := mutation.Session
	next.Version = mutation.Result.Version
	rec.aggregate = next
	rec.commands[mutation.CommandID] = commandRecord{
		payloadHash: mutation.PayloadHash,
		result:      mutation.Result,
	}
	return mutation.Result, nil
}

// MemoryCheckpointStore is an in-memory CheckpointStore for contract tests.
type MemoryCheckpointStore struct {
	mu          sync.Mutex
	checkpoints map[SessionID][]Checkpoint
}

// NewMemoryCheckpointStore builds an empty checkpoint store.
func NewMemoryCheckpointStore() *MemoryCheckpointStore {
	return &MemoryCheckpointStore{checkpoints: make(map[SessionID][]Checkpoint)}
}

// SaveCheckpoint appends a checkpoint for the session.
func (s *MemoryCheckpointStore) SaveCheckpoint(ctx context.Context, id SessionID, checkpoint Checkpoint) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	checkpoint.SessionID = id
	s.checkpoints[id] = append(s.checkpoints[id], checkpoint)
	return nil
}

// ListInterrupted returns every stored checkpoint.
func (s *MemoryCheckpointStore) ListInterrupted(ctx context.Context) ([]Checkpoint, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Checkpoint
	for _, cps := range s.checkpoints {
		out = append(out, cps...)
	}
	return out, nil
}
