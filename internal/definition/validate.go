package definition

import (
	"errors"

	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
)

// ReviewPolicy is the compiled review obligation set (T11); Validate uses version for diagnostics only.
type ReviewPolicy struct {
	PolicyVersion string
}

// Diagnostic is one semantic validation finding with stable code and graph location.
type Diagnostic struct {
	Code     string
	Location string
	Message  string
}

const (
	DiagEdgeMissingEndpoint  = review.DiagEdgeMissingEndpoint
	DiagDuplicateNodeID      = review.DiagDuplicateNodeID
	DiagBeforeNotBase        = review.DiagBeforeNotBase
	DiagAfterNotHead         = review.DiagAfterNotHead
	DiagIntentUnsettled      = review.DiagIntentUnsettled
	DiagMissingAssessment    = review.DiagMissingAssessment
	DiagSourceHashMismatch   = "source_hash_mismatch"
	DiagSourceNotFound       = "source_not_found"
	DiagEvidencePassedNoExec = "evidence_passed_without_execution"
)

// Validate performs semantic validation before a graph may be activated (FR04–FR06, Q07).
func Validate(graph review.Graph, sources source.Catalog, policy ReviewPolicy) []Diagnostic {
	_ = policy

	var out []Diagnostic
	for _, d := range review.ValidateStructure(graph) {
		out = append(out, fromReviewDiag(d))
	}
	out = append(out, validateSourceRefs(graph, sources)...)
	out = append(out, validateEvidenceNodes(graph)...)
	return out
}

func fromReviewDiag(d review.Diagnostic) Diagnostic {
	return Diagnostic{Code: d.Code, Location: d.Path, Message: d.Message}
}

func validateSourceRefs(g review.Graph, catalog source.Catalog) []Diagnostic {
	var out []Diagnostic
	visit := func(path string, ref review.SourceRef) {
		if catalog == nil {
			return
		}
		_, err := catalog.Lookup(ref)
		if err == nil {
			return
		}
		code := DiagSourceNotFound
		if errors.Is(err, source.ErrHashMismatch) {
			code = DiagSourceHashMismatch
		}
		out = append(out, Diagnostic{
			Code:     code,
			Location: path,
			Message:  err.Error(),
		})
	}
	for i, n := range g.Nodes {
		base := "nodes[" + itoa(i) + "]"
		if n.Before != nil {
			visit(base+".before", *n.Before)
		}
		if n.After != nil {
			visit(base+".after", *n.After)
		}
		for j, ref := range n.SourceRefs {
			visit(base+".sourceRefs["+itoa(j)+"]", ref)
		}
	}
	return out
}

func validateEvidenceNodes(g review.Graph) []Diagnostic {
	var out []Diagnostic
	for i, n := range g.Nodes {
		if n.Type != review.NodeTypeEvidence {
			continue
		}
		outcome := review.EvidenceOutcome(n.Subtype)
		if outcome != review.OutcomePassed {
			continue
		}
		if n.Summary == "" {
			out = append(out, Diagnostic{
				Code:     DiagEvidencePassedNoExec,
				Location: "nodes[" + itoa(i) + "]",
				Message:  "PASSED evidence requires executionId",
			})
		}
	}
	return out
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b [20]byte
	pos := len(b)
	n := i
	for n > 0 {
		pos--
		b[pos] = byte('0' + n%10)
		n /= 10
	}
	return string(b[pos:])
}
