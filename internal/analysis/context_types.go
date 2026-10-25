package analysis

import (
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
)

// Lens names group facts and changed paths for split planning.
const (
	LensBehavior   = "behavior"
	LensContracts  = "contracts"
	LensData       = "data"
	LensUnassigned = "unassigned"
)

// CoverageFull means the selected source span is included whole.
const CoverageFull = "full"

// CoverageFragment means only the referenced span is included.
const CoverageFragment = "fragment"

// PlanFull means every selected source fit the code allowance.
const PlanFull = "full"

// PlanFragment means at least one source is a partial span.
const PlanFragment = "fragment"

// PlanSplit means the planner deferred paths or facts to a follow-up task.
const PlanSplit = "split"

// EstimateMethod is the token estimator documented for the 16k profile.
const EstimateMethod = "ceil(UTF-8 bytes/3)"

// MaxChangedPathsPerPlan is the diff size that triggers symbol/lens splitting.
const MaxChangedPathsPerPlan = 200

// Task is one context build for an analysis attempt.
type Task struct {
	AnalysisID   string
	Lens         string
	Focus        []string
	ChangedPaths []string
}

// Budget is the provider window and category caps for one request.
type Budget struct {
	Window        int
	Host          int
	Tools         int
	Spec          int
	OutputReserve int
	Safety        int
	CodeCap       int
}

// ProfileDev16K returns the nominal dev16k profile from CONTEXT-PROTOCOL.
func ProfileDev16K() Budget {
	return Budget{
		Window:        16000,
		Host:          3000,
		Tools:         1500,
		Spec:          4500,
		OutputReserve: 3000,
		Safety:        1500,
		CodeCap:       2500,
	}
}

// TokenBreakdown records category totals for the built package.
type TokenBreakdown struct {
	Method           string
	IsEstimate       bool
	Host             int
	Tools            int
	Spec             int
	Code             int
	ToolHistory      int
	OutputReserve    int
	Safety           int
	Window           int
	CountedInput     int
	CountedWithTools int
}

// ContextManifest captures omissions, coverage mode, and token estimates.
type ContextManifest struct {
	Plan        string
	Tokens      TokenBreakdown
	Omissions   []source.Omission
	Diagnostics []source.Diagnostic
}

// SourceSlice is one source excerpt selected for the model prompt.
type SourceSlice struct {
	Ref      review.SourceRef
	Coverage string
	Text     string
}

// ContextPackage is the deterministic input package for analysis.ModelClient.
type ContextPackage struct {
	Snapshot review.SnapshotRef
	Facts    source.FactBatch
	Sources  []SourceSlice
	Manifest ContextManifest
}
