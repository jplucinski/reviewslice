package review

// EvidenceKind classifies stored proof about a claim.
type EvidenceKind string

// EvidenceOutcome is execution state for test or check evidence.
type EvidenceOutcome string

const (
	OutcomeNotRun  EvidenceOutcome = "NOT_RUN"
	OutcomePassed  EvidenceOutcome = "PASSED"
	OutcomeFailed  EvidenceOutcome = "FAILED"
	OutcomeUnknown EvidenceOutcome = "UNKNOWN"
	OutcomeStale   EvidenceOutcome = "STALE"
)

// Evidence links a claim to source refs and optional execution metadata.
type Evidence struct {
	ID          EvidenceID      `json:"id"`
	Kind        EvidenceKind    `json:"kind"`
	SourceRefs  []SourceRef     `json:"sourceRefs"`
	ExecutionID string          `json:"executionId,omitempty"`
	Outcome     EvidenceOutcome `json:"outcome"`
}

// EvidenceID identifies one evidence record in a graph session.
type EvidenceID string
