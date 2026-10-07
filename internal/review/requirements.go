package review

// RequirementStatus is satisfaction state for one review requirement.
type RequirementStatus string

const (
	ReqMissing   RequirementStatus = "missing"
	ReqPartial   RequirementStatus = "partial"
	ReqSatisfied RequirementStatus = "satisfied"
	ReqStale     RequirementStatus = "stale"
	ReqWaived    RequirementStatus = "waived"
)

// ReviewRequirement binds a policy check to a graph target.
type ReviewRequirement struct {
	ID            RequirementID       `json:"id"`
	TargetID      NodeID              `json:"targetId"`
	Dimension     AssessmentDimension `json:"dimension"`
	CheckType     string              `json:"checkType"`
	RequiredDepth string              `json:"requiredDepth"`
	Applicability string              `json:"applicability"`
	PolicyVersion string              `json:"policyVersion"`
}

// RequirementID identifies one requirement record.
type RequirementID string

// RequirementResult records evaluation of a requirement against evidence.
type RequirementResult struct {
	RequirementID RequirementID     `json:"requirementId"`
	Status        RequirementStatus `json:"status"`
	EvidenceIDs   []EvidenceID      `json:"evidenceIds"`
	DecisionIDs   []DecisionID      `json:"decisionIds"`
}

// DecisionID identifies a human decision record (declared for later engine use).
type DecisionID string
