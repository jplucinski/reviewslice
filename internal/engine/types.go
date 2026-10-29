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
	Feedback  []FeedbackRecord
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
	// ReanalysisRequested is true when feedback or invalidation schedules another analysis pass.
	ReanalysisRequested bool
	ReanalysisTargets   []review.NodeID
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

// FeedbackVerdict is human feedback on a model claim (UI: correct/incorrect/missing).
type FeedbackVerdict string

const (
	FeedbackCorrect   FeedbackVerdict = "correct"
	FeedbackIncorrect FeedbackVerdict = "incorrect"
	FeedbackMissing   FeedbackVerdict = "missing"
)

// FeedbackCommand records structured feedback on a claim node (C5).
// ExpectedVersion and Snapshot are the caller's view of the session.
// Actor is supplied by the channel argument, not by this payload.
type FeedbackCommand struct {
	CommandID       string
	SessionID       SessionID
	TargetID        review.NodeID
	Verdict         FeedbackVerdict
	Comment         string
	ExpectedVersion Version
	Snapshot        review.SnapshotRef
}

// FeedbackRecord is one persisted feedback entry with author and snapshot SHA.
// Later records append; they do not replace earlier ones or erase graph history.
// Feedback stays in the session aggregate only and is not a provider training upload.
type FeedbackRecord struct {
	TargetID         review.NodeID
	Verdict          FeedbackVerdict
	Comment          string
	Actor            Actor
	Snapshot         review.SnapshotRef
	CorrectionNodeID review.NodeID
}

// Checkpoint captures an interrupted job for recovery scheduling.
type Checkpoint struct {
	SessionID SessionID
	JobID     string
	Phase     string
}
