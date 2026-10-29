package engine

import (
	"context"
	"fmt"

	"github.com/jedrz/changegraph/internal/review"
)

// CoverageBreakdown aggregates requirement status counts for one slice.
type CoverageBreakdown struct {
	Denominator int
	Satisfied   int
	Partial     int
	Missing     int
	Stale       int
	Waived      int
}

// CoverageReport is strict review coverage for one snapshot and policy version (FR12).
type CoverageReport struct {
	Snapshot             review.SnapshotRef
	PolicyVersion        string
	Denominator          int
	Satisfied            int
	Partial              int
	Missing              int
	Stale                int
	Waived               int
	StrictPercent        *float64
	StrictCoverageLabel  string
	ReadinessOK          bool
	UnknownApplicability int
	ByDimension          map[review.AssessmentDimension]CoverageBreakdown
	ByCheckType          map[string]CoverageBreakdown
	HighRisk             CoverageBreakdown
	VisitedDistinct      int
	DeepestLevel         string
}

// CalculateCoverage derives strict coverage from requirements and recorded results.
// Navigation depth (visitedDistinct) is not an input; opening items does not satisfy obligations.
func CalculateCoverage(graph review.Graph, requirements []review.ReviewRequirement, results []review.RequirementResult) CoverageReport {
	byResult := make(map[review.RequirementID]review.RequirementStatus, len(results))
	for _, r := range results {
		byResult[r.RequirementID] = r.Status
	}

	riskTargets := highRiskTargets(graph)

	report := CoverageReport{
		Snapshot:            graph.Snapshot,
		StrictCoverageLabel: "N/A",
		ByDimension:         make(map[review.AssessmentDimension]CoverageBreakdown),
		ByCheckType:         make(map[string]CoverageBreakdown),
	}

	for _, req := range requirements {
		if report.PolicyVersion == "" {
			report.PolicyVersion = req.PolicyVersion
		}
		if !countsInDenominator(req.Applicability) {
			continue
		}
		status := byResult[req.ID]
		if status == "" {
			status = review.ReqMissing
		}
		if req.Applicability == "unknown" {
			report.UnknownApplicability++
		}

		report.Denominator++
		accumulateStatus(&report, status)
		dim := report.ByDimension[req.Dimension]
		accumulateBreakdown(&dim, status)
		report.ByDimension[req.Dimension] = dim
		ct := report.ByCheckType[req.CheckType]
		accumulateBreakdown(&ct, status)
		report.ByCheckType[req.CheckType] = ct
		if riskTargets[req.TargetID] {
			accumulateBreakdown(&report.HighRisk, status)
		}
	}

	if report.Denominator > 0 {
		pct := 100 * float64(report.Satisfied) / float64(report.Denominator)
		report.StrictPercent = &pct
		report.StrictCoverageLabel = fmt.Sprintf("%.1f%%", pct)
	}

	report.ReadinessOK = report.Partial == 0 && report.Missing == 0 && report.Stale == 0 &&
		report.UnknownApplicability == 0
	return report
}

// GetCoverage loads the current session graph and returns coverage for stored obligations.
func (s *Service) GetCoverage(ctx context.Context, id SessionID) (CoverageReport, error) {
	store := sessionStoreFor(s)
	if store == nil {
		return CoverageReport{}, ErrSessionStoreRequired
	}
	if err := ctx.Err(); err != nil {
		return CoverageReport{}, err
	}
	agg, err := store.Load(ctx, id)
	if err != nil {
		return CoverageReport{}, err
	}
	if agg.ID == "" {
		return CoverageReport{}, fmt.Errorf("session not found")
	}
	report := CalculateCoverage(agg.Graph, nil, nil)
	report.VisitedDistinct = visitedDistinct(agg.Visits)
	report.DeepestLevel = deepestDepth(agg.Visits)
	return report, nil
}

func countsInDenominator(applicability string) bool {
	switch applicability {
	case "not_applicable":
		return false
	default:
		return true
	}
}

func accumulateStatus(report *CoverageReport, status review.RequirementStatus) {
	switch status {
	case review.ReqSatisfied:
		report.Satisfied++
	case review.ReqPartial:
		report.Partial++
	case review.ReqStale:
		report.Stale++
	case review.ReqWaived:
		report.Waived++
	default:
		report.Missing++
	}
}

func accumulateBreakdown(b *CoverageBreakdown, status review.RequirementStatus) {
	b.Denominator++
	switch status {
	case review.ReqSatisfied:
		b.Satisfied++
	case review.ReqPartial:
		b.Partial++
	case review.ReqStale:
		b.Stale++
	case review.ReqWaived:
		b.Waived++
	default:
		b.Missing++
	}
}

func highRiskTargets(g review.Graph) map[review.NodeID]bool {
	out := make(map[review.NodeID]bool)
	for _, n := range g.Nodes {
		if n.Type == review.NodeTypeRisk {
			out[n.ID] = true
		}
	}
	return out
}
