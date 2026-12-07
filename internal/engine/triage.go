package engine

import (
	"fmt"
	"sort"

	"github.com/jedrz/changegraph/internal/definition"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source/guard"
)

// TriageOutcome is the review-by-exception classification for one snapshot.
type TriageOutcome string

const (
	TriageAutoAcceptable TriageOutcome = "auto_acceptable"
	TriageManualRequired TriageOutcome = "manual_review_required"
)

// EscalationReason explains one deterministic reason manual review is required.
type EscalationReason struct {
	Code   string `json:"code"`
	Detail string `json:"detail"`
	Path   string `json:"path,omitempty"`
}

// TriageInput holds deterministic inputs for review-by-exception classification.
type TriageInput struct {
	Snapshot          review.SnapshotRef
	Policy            definition.ReviewPolicy
	ChangedPaths      []string
	Graph             review.Graph
	GuardFindings     []guard.Finding
	Evidence          []review.Evidence
	IrreversiblePaths []string
	Adequacy          AdequacyPolicy
}

// TriageReport is the deterministic output of TriageChange.
type TriageReport struct {
	Snapshot        review.SnapshotRef       `json:"snapshot"`
	PolicyVersion   string                   `json:"policyVersion"`
	Outcome         TriageOutcome            `json:"outcome"`
	MatchedClass    string                   `json:"matchedClass,omitempty"`
	AuthorizedBy    string                   `json:"authorizedBy,omitempty"`
	Reversibility   definition.Reversibility `json:"reversibility,omitempty"`
	Escalations     []EscalationReason       `json:"escalations"`
	RequiredChecks  []definition.CheckType   `json:"requiredChecks,omitempty"`
	SatisfiedChecks []definition.CheckType   `json:"satisfiedChecks,omitempty"`
}

// TriageChange classifies a change purely from diff paths, guard findings, assessments, and evidence.
func TriageChange(in TriageInput) TriageReport {
	report := TriageReport{
		Snapshot:      in.Snapshot,
		PolicyVersion: in.Policy.PolicyVersion,
		Outcome:       TriageManualRequired,
		Escalations:   []EscalationReason{},
	}

	for _, f := range in.GuardFindings {
		report.Escalations = append(report.Escalations, EscalationReason{
			Code:   string(f.Code),
			Detail: f.Detail,
			Path:   f.Path,
		})
	}

	matched, ok := matchAuthorizedClass(in.Policy.Classes, in.ChangedPaths)
	if !ok {
		report.Escalations = append(report.Escalations, EscalationReason{
			Code:   "outside_authorized_class",
			Detail: "changed paths do not fit any authorized class in policy",
		})
		return report
	}

	report.MatchedClass = matched.Name
	report.AuthorizedBy = matched.AuthorizedBy
	report.Reversibility = matched.Reversibility
	report.RequiredChecks = append([]definition.CheckType(nil), matched.RequiredChecks...)

	if len(in.IrreversiblePaths) > 0 && matched.Reversibility != definition.Irreversible {
		for _, p := range in.IrreversiblePaths {
			report.Escalations = append(report.Escalations, EscalationReason{
				Code:   "irreversible_change_in_reversible_class",
				Detail: "irreversible path requires an irreversible-authorized class or manual review",
				Path:   p,
			})
		}
	}

	for _, dim := range matched.ForbiddenDimensions {
		if status, blocked := forbiddenDimensionBlocked(in.Graph.Assessments, dim); blocked {
			report.Escalations = append(report.Escalations, EscalationReason{
				Code:   "forbidden_dimension_impact",
				Detail: fmt.Sprintf("dimension %s has status %s", dim, status),
			})
		}
	}

	passedKinds := passedCheckKinds(in.Evidence, in.Adequacy)
	for _, chk := range matched.RequiredChecks {
		if chk == definition.CheckHumanReview {
			report.Escalations = append(report.Escalations, EscalationReason{
				Code:   "human_review_required_by_class",
				Detail: fmt.Sprintf("class %s explicitly requires human_review", matched.Name),
			})
			continue
		}
		if passedKinds[string(chk)] {
			report.SatisfiedChecks = append(report.SatisfiedChecks, chk)
		} else {
			report.Escalations = append(report.Escalations, EscalationReason{
				Code:   "missing_required_check",
				Detail: fmt.Sprintf("required check %s has no PASSED evidence", chk),
			})
		}
	}

	if len(report.Escalations) == 0 {
		report.Outcome = TriageAutoAcceptable
	}
	return report
}

func matchAuthorizedClass(classes []definition.AuthorizedClass, paths []string) (definition.AuthorizedClass, bool) {
	sorted := append([]string(nil), paths...)
	sort.Strings(sorted)
	for _, cls := range classes {
		if cls.MatchesPaths(sorted) {
			return cls, true
		}
	}
	return definition.AuthorizedClass{}, false
}

func forbiddenDimensionBlocked(assessments []review.Assessment, dim string) (review.ImpactStatus, bool) {
	for _, a := range assessments {
		if string(a.Dimension) == dim {
			if a.Status != review.ImpactUnaffected {
				return a.Status, true
			}
			return a.Status, false
		}
	}
	return "", false
}

func passedCheckKinds(evidence []review.Evidence, pol AdequacyPolicy) map[string]bool {
	out := make(map[string]bool, len(evidence))
	for _, ev := range evidence {
		if ok, _ := CheckEvidenceSufficientForAutoAccept(ev, pol); ok {
			out[string(ev.Kind)] = true
		}
	}
	return out
}
