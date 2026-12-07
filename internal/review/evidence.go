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

// CheckOrigin identifies which revision supplied the verification check itself.
type CheckOrigin string

const (
	OriginBase     CheckOrigin = "BASE"
	OriginExternal CheckOrigin = "EXTERNAL_REF"
	OriginHead     CheckOrigin = "HEAD"
	OriginUnknown  CheckOrigin = "UNKNOWN"
)

// IndependenceFlags records the three dimensions of verification independence.
type IndependenceFlags struct {
	AuthorityOK         bool     `json:"authorityOk"`
	ExecutionOK         bool     `json:"executionOk"`
	ReasoningOK         bool     `json:"reasoningOk"`
	CorrelatedReasoning bool     `json:"correlatedReasoning,omitempty"`
	Notes               []string `json:"notes,omitempty"`
}

// AdequacyMetrics stores empirical quality signals for the verification suite itself.
type AdequacyMetrics struct {
	MutationScore       *float64 `json:"mutationScore,omitempty"`
	FaultInjectionPass  *bool    `json:"faultInjectionPass,omitempty"`
	DefectDetectionRate *float64 `json:"defectDetectionRate,omitempty"`
	FalsePositiveRate   *float64 `json:"falsePositiveRate,omitempty"`
}

// Evidence links a claim to source refs and optional execution metadata.
type Evidence struct {
	ID               EvidenceID         `json:"id"`
	Kind             EvidenceKind       `json:"kind"`
	SourceRefs       []SourceRef        `json:"sourceRefs"`
	ExecutionID      string             `json:"executionId,omitempty"`
	Outcome          EvidenceOutcome    `json:"outcome"`
	CheckOrigin      CheckOrigin        `json:"checkOrigin,omitempty"`
	AuthorModelID    string             `json:"authorModelId,omitempty"`
	VerifierModelID  string             `json:"verifierModelId,omitempty"`
	Nondeterministic bool               `json:"nondeterministic,omitempty"`
	Independence     *IndependenceFlags `json:"independence,omitempty"`
	Adequacy         *AdequacyMetrics   `json:"adequacy,omitempty"`
}

// EvidenceID identifies one evidence record in a graph session.
type EvidenceID string
