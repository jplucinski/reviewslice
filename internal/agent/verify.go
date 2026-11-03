package agent

import (
	"bytes"
	"strings"

	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
)

const (
	// CodeInventedSource means a ref is missing from the catalog or its hash does not match.
	CodeInventedSource = "invented_source"
	// CodeInventedPassed means the author text claims PASSED evidence.
	CodeInventedPassed = "invented_passed"
	// CodeHumanDecision means the author text claims a human decision or HUMAN provenance.
	CodeHumanDecision = "human_decision"
	// CodeUnresolved means a claim contradicts the snapshot or another claim.
	CodeUnresolved = "unresolved"
)

// GraphFinding is one rejected or unresolved node in a verification report.
type GraphFinding struct {
	NodeID review.NodeID
	Code   string
}

// VerificationReport is the verifier result for one proposed author graph.
// Imported nodes are authored AGENT. Assessments stay not_analyzed.
type VerificationReport struct {
	Imported   review.Graph
	Rejected   []GraphFinding
	Unresolved []GraphFinding
}

// VerifyAuthorGraph checks refs and provenance independently of the author.
// PASSED evidence and human decisions from the proposal are rejected.
// A semantic contradiction stays in the import with status UNKNOWN.
// The author's assessments are not copied onto the imported graph.
func VerifyAuthorGraph(proposed review.Graph, sources source.Catalog) VerificationReport {
	report := VerificationReport{
		Imported: review.Graph{
			SchemaVersion: proposed.SchemaVersion,
			GraphID:       proposed.GraphID,
			Snapshot:      proposed.Snapshot,
			Completeness:  proposed.Completeness,
		},
	}
	if report.Imported.SchemaVersion == "" {
		report.Imported.SchemaVersion = "1.0"
	}

	rejected := make(map[review.NodeID]bool, len(proposed.Nodes))
	for _, n := range proposed.Nodes {
		code, ok := rejectAuthorNode(n, sources)
		if !ok {
			continue
		}
		report.Rejected = append(report.Rejected, GraphFinding{NodeID: n.ID, Code: code})
		rejected[n.ID] = true
	}

	unresolved := contradictionIDs(proposed, sources, rejected)
	for _, n := range proposed.Nodes {
		if rejected[n.ID] {
			continue
		}
		imported := n
		imported.Provenance.AuthorKind = review.AuthorAgent
		if unresolved[n.ID] {
			imported.Provenance.Status = review.StatusUnknown
			report.Unresolved = append(report.Unresolved, GraphFinding{NodeID: n.ID, Code: CodeUnresolved})
		}
		report.Imported.Nodes = append(report.Imported.Nodes, imported)
	}
	for _, e := range proposed.Edges {
		if rejected[e.FromID] || rejected[e.ToID] {
			continue
		}
		e.Provenance.AuthorKind = review.AuthorAgent
		if unresolved[e.FromID] || unresolved[e.ToID] {
			e.Provenance.Status = review.StatusUnknown
		}
		report.Imported.Edges = append(report.Imported.Edges, e)
	}
	if len(report.Imported.Nodes) > 0 {
		report.Imported.Assessments = openAssessments()
	}
	return report
}

func rejectAuthorNode(n review.Node, catalog source.Catalog) (string, bool) {
	if n.Type == review.NodeTypeDecision || n.Provenance.AuthorKind == review.AuthorHuman || strings.EqualFold(n.Subtype, "human_review") {
		return CodeHumanDecision, true
	}
	if n.Type == review.NodeTypeEvidence && review.EvidenceOutcome(n.Subtype) == review.OutcomePassed {
		return CodeInventedPassed, true
	}
	refs := authorRefs(n)
	if len(refs) == 0 || catalog == nil {
		return CodeInventedSource, true
	}
	for _, ref := range refs {
		if _, err := catalog.Lookup(ref); err != nil {
			return CodeInventedSource, true
		}
	}
	return "", false
}

func authorRefs(n review.Node) []review.SourceRef {
	refs := make([]review.SourceRef, 0, len(n.SourceRefs)+2)
	if n.Before != nil {
		refs = append(refs, *n.Before)
	}
	if n.After != nil {
		refs = append(refs, *n.After)
	}
	refs = append(refs, n.SourceRefs...)
	return refs
}

func contradictionIDs(g review.Graph, catalog source.Catalog, rejected map[review.NodeID]bool) map[review.NodeID]bool {
	out := map[review.NodeID]bool{}
	denies := false
	for _, a := range g.Assessments {
		if a.Status == review.ImpactUnaffected {
			denies = true
			break
		}
	}
	for _, n := range g.Nodes {
		if rejected[n.ID] {
			continue
		}
		if deniesChange(n) && snapshotDiffers(n, catalog) {
			out[n.ID] = true
		}
		if denies && snapshotDiffers(n, catalog) {
			out[n.ID] = true
		}
	}
	for _, e := range g.Edges {
		if !strings.EqualFold(string(e.Relation), "contradicts") {
			continue
		}
		if rejected[e.FromID] || rejected[e.ToID] {
			continue
		}
		out[e.FromID] = true
		out[e.ToID] = true
	}
	return out
}

func deniesChange(n review.Node) bool {
	text := strings.ToLower(n.Title + "\n" + n.Summary)
	for _, phrase := range []string{"backward compatible", "backwards compatible", "unaffected", "no impact", "no change"} {
		if strings.Contains(text, phrase) {
			return true
		}
	}
	return false
}

func snapshotDiffers(n review.Node, catalog source.Catalog) bool {
	if n.Before == nil || n.After == nil || catalog == nil {
		return false
	}
	before, err := catalog.Lookup(*n.Before)
	if err != nil {
		return false
	}
	after, err := catalog.Lookup(*n.After)
	if err != nil {
		return false
	}
	return !bytes.Equal(before.Bytes, after.Bytes)
}

func openAssessments() []review.Assessment {
	dims := review.RequiredAssessmentDimensions()
	out := make([]review.Assessment, 0, len(dims))
	for _, dim := range dims {
		out = append(out, review.Assessment{Dimension: dim, Status: review.ImpactNotAnalyzed})
	}
	return out
}
