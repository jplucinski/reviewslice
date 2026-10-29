// Package engine defines session aggregates, command DTOs, and store ports (T62).
package engine

import (
	"github.com/jedrz/changegraph/internal/review"
)

// SessionID identifies one review session.
type SessionID string

// Version is the optimistic concurrency counter for a session aggregate.
type Version int64

// SessionState follows CONTRACTS C10 lifecycle values used by the engine.
type SessionState string

const (
	SessionCreated    SessionState = "CREATED"
	SessionCollecting SessionState = "COLLECTING"
	SessionAnalyzing  SessionState = "ANALYZING"
	SessionReviewable SessionState = "REVIEWABLE"
	SessionInReview   SessionState = "IN_REVIEW"
	SessionCompleted  SessionState = "COMPLETED"
	SessionFailed     SessionState = "FAILED"
	SessionCancelled  SessionState = "CANCELLED"
)

// Actor is the authenticated principal for a command. Transport maps credentials.
type Actor struct {
	Kind review.AuthorKind
	ID   string
}

// SessionAggregate is the persisted session graph and metadata.
type SessionAggregate struct {
	ID        SessionID
	Version   Version
	State     SessionState
	Snapshot  review.SnapshotRef
	Graph     review.Graph
	Decisions []DecisionRecord
	Visits    []VisitRecord
}

// DecisionRecord stores an accepted human or agent decision with provenance.
// Later records are appended; a new decision does not replace an earlier one.
type DecisionRecord struct {
	NodeID        review.NodeID
	Status        string
	Actor         Actor
	Reason        string
	Snapshot      review.SnapshotRef
	ObligationIDs []review.RequirementID
}

// CommandResult is the stored outcome of one committed command.
type CommandResult struct {
	CommandID            string
	Version              Version
	ConfirmedObligations []review.RequirementID
}

// Mutation is one atomic session write with idempotency metadata.
type Mutation struct {
	Session         SessionAggregate
	ExpectedVersion Version
	CommandID       string
	PayloadHash     string
	Result          CommandResult
}

// DecisionCommand records a review decision (C5).
// ExpectedVersion and Snapshot are the caller's view of the session.
// Actor is supplied by the channel argument, not by this payload.
type DecisionCommand struct {
	CommandID       string
	SessionID       SessionID
	NodeID          review.NodeID
	Status          string
	Reason          string
	ExpectedVersion Version
	Snapshot        review.SnapshotRef
	ObligationIDs   []review.RequirementID
}

// VisitKind separates navigation from an explicit review or verification.
type VisitKind string

const (
	// VisitVisited is a navigation event. It does not satisfy an obligation.
	VisitVisited VisitKind = "visited"
	// VisitReviewed is an explicit review mark, distinct from a human decision.
	VisitReviewed VisitKind = "reviewed"
	// VisitVerified records evidence verification, distinct from visited and reviewed.
	VisitVerified VisitKind = "verified"
)

// VisitCommand records one navigation or depth event (C5).
// ExpectedVersion and Snapshot are the caller's view of the session.
// Actor is supplied by the channel argument, not by this payload.
type VisitCommand struct {
	CommandID       string
	SessionID       SessionID
	NodeID          review.NodeID
	Lens            string
	Depth           string
	Kind            VisitKind
	Projection      string
	ExpectedVersion Version
	Snapshot        review.SnapshotRef
}

// VisitRecord is one persisted visit. Repeated projections stay in the log.
type VisitRecord struct {
	NodeID     review.NodeID
	Lens       string
	Depth      string
	Kind       VisitKind
	Projection string
	Actor      Actor
	Snapshot   review.SnapshotRef
}

// UpdateSnapshotCommand replaces the active snapshot (C5).
type UpdateSnapshotCommand struct {
	CommandID string
	SessionID SessionID
	Snapshot  review.SnapshotRef
}

// FeedbackCommand records structured feedback on a fragment (C5).
type FeedbackCommand struct {
	CommandID string
	SessionID SessionID
	TargetID  review.NodeID
	Body      string
}

// Checkpoint captures an interrupted job for recovery scheduling.
type Checkpoint struct {
	SessionID SessionID
	JobID     string
	Phase     string
}
