package definition

// CheckType is one review obligation kind from the repo policy.
type CheckType string

const (
	CheckSemanticAnalysis CheckType = "semantic_analysis"
	CheckHumanReview      CheckType = "human_review"
	CheckTestRun          CheckType = "test_run"
	CheckStaticAnalysis   CheckType = "static_analysis"
	CheckCompatibility    CheckType = "compatibility_check"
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
}
