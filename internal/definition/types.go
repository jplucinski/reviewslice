package definition

// CheckType is one review obligation kind from the repo policy.
type CheckType string

const (
	CheckSemanticAnalysis CheckType = "semantic_analysis"
	CheckHumanReview      CheckType = "human_review"
	CheckTestRun          CheckType = "test_run"
	CheckStaticAnalysis   CheckType = "static_analysis"
	CheckCompatibility    CheckType = "compatibility_check"
	CheckPropertyCheck    CheckType = "property_check"
	CheckFormalProof      CheckType = "formal_proof"
	CheckMutationCheck    CheckType = "mutation_check"
	CheckStagedRollout    CheckType = "staged_rollout_monitor"
)

// Applicability is whether an obligation counts in the coverage denominator.
// Unknown stays in the denominator as a gap. Not applicable requires a reason.
type Applicability string

const (
	ApplicabilityApplicable    Applicability = "applicable"
	ApplicabilityNotApplicable Applicability = "not_applicable"
	ApplicabilityUnknown       Applicability = "unknown"
)

// Obligation is one typed review duty produced by CompilePolicy.
type Obligation struct {
	Dimension     string
	Subtype       string
	CheckType     CheckType
	Applicability Applicability
	Reason        string
	AuthorKind    string
	AuthorID      string
	Gap           bool
}

// Actual is a recorded review status. It does not satisfy the obligation.
type Actual struct {
	CheckType CheckType
	Status    string
}

// ReviewDefinition is the authoring form of a repo policy before compilation.
type ReviewDefinition struct {
	ID         string
	Depth      string
	Rules      []Rule
	Dimensions []DimensionClause
	Actuals    []Actual
	Protected  []ProtectedArtifactRule
	Classes    []AuthorizedClass
}

// Reversibility classifies whether a change's production effects can be rolled back automatically.
type Reversibility string

const (
	Reversible   Reversibility = "reversible"
	Irreversible Reversibility = "irreversible"
)

// AuthorizedClass defines one class of change eligible for automated acceptance under review by exception.
type AuthorizedClass struct {
	Name                string
	AllowedPaths        []string
	ForbiddenDimensions []string
	Reversibility       Reversibility
	RequiredChecks      []CheckType
	AuthorizedBy        string
	AuthorizedAt        string
}

// ProtectedCategory classifies an artifact that implementation agents must not modify without review.
type ProtectedCategory string

const (
	ProtectedSpec             ProtectedCategory = "spec"
	ProtectedVerificationTest ProtectedCategory = "verification_test"
	ProtectedBuildCI          ProtectedCategory = "build_and_ci"
	ProtectedTestDiscovery    ProtectedCategory = "test_discovery"
	ProtectedAgentPermissions ProtectedCategory = "agent_permissions"
	ProtectedPolicyDefinition ProtectedCategory = "policy_definition"
	ProtectedDeployMonitor    ProtectedCategory = "deployment_monitor"
)

// ProtectedArtifactRule binds one path glob to a protected category.
type ProtectedArtifactRule struct {
	Category ProtectedCategory
	Pattern  string
}

// Rule binds check types to a dimension and optional subtype.
type Rule struct {
	Dimension string
	Subtype   string
	Checks    []CheckType
}

// DimensionClause records applicability of one dimension.
type DimensionClause struct {
	Dimension     string
	Applicability Applicability
	Reason        string
	AuthorKind    string
	AuthorID      string
}

// ReviewPolicy is the compiled review obligation set.
type ReviewPolicy struct {
	PolicyVersion string
	RequiredDepth string
	Obligations   []Obligation
	Actuals       []Actual
	Protected     []ProtectedArtifactRule
	Classes       []AuthorizedClass
}
