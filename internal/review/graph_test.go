package review_test

import (
	"testing"
	"time"

	"github.com/jedrz/changegraph/internal/review"
)

func TestGraph(t *testing.T) {
	snap := review.SnapshotRef{
		RepoID:  "repo-1",
		BaseSHA: "base-sha",
		HeadSHA: "head-sha",
	}
	prov := review.Provenance{
		AuthorKind:    review.AuthorTool,
		AuthorID:      "tool-1",
		CreatedAt:     time.Date(2026, 10, 7, 12, 0, 0, 0, time.UTC),
		SchemaVersion: "1.0",
		Snapshot:      snap,
		Status:        review.StatusFact,
	}

	t.Run("all_node_types", func(t *testing.T) {
		nodes := make([]review.Node, 0, len(review.CanonicalNodeTypes()))
		for i, nt := range review.CanonicalNodeTypes() {
			nodeProv := prov
			if nt == review.NodeTypeIntent {
				nodeProv = provWithStatus(prov, review.StatusUnknown)
			}
			nodes = append(nodes, review.Node{
				ID:         review.NodeID("node-" + string(nt)),
				Type:       nt,
				Title:      string(nt),
				Summary:    "summary",
				Provenance: nodeProv,
			})
			if i == 0 {
				nodes[0].Before = ref(snap, review.SideBase)
				nodes[0].After = ref(snap, review.SideHead)
			}
		}
		g := graphWithAssessments(snap, nodes, nil)
		if diags := review.ValidateStructure(g); len(diags) != 0 {
			t.Fatalf("ValidateStructure = %+v", diags)
		}
	})

	t.Run("six_dimensions", func(t *testing.T) {
		g := graphWithAssessments(snap, []review.Node{changeNode(snap, prov)}, nil)
		if len(g.Assessments) != len(review.RequiredAssessmentDimensions()) {
			t.Fatalf("assessments = %d", len(g.Assessments))
		}
		for _, dim := range review.RequiredAssessmentDimensions() {
			found := false
			for _, a := range g.Assessments {
				if a.Dimension == dim && a.Status == review.ImpactNotAnalyzed {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("missing not_analyzed assessment for %s", dim)
			}
		}
	})

	t.Run("before_base_after_head", func(t *testing.T) {
		g := graphWithAssessments(snap, []review.Node{
			{
				ID:         "n1",
				Type:       review.NodeTypeChange,
				Title:      "change",
				Summary:    "diff",
				Before:     ref(snap, review.SideBase),
				After:      ref(snap, review.SideHead),
				Provenance: prov,
			},
		}, nil)
		if diags := review.ValidateStructure(g); len(diags) != 0 {
			t.Fatalf("valid graph: %+v", diags)
		}

		bad := g
		bad.Nodes[0].Before = ref(snap, review.SideHead)
		if !hasCode(review.ValidateStructure(bad), review.DiagBeforeNotBase) {
			t.Fatal("expected before_not_base")
		}

		bad = g
		bad.Nodes[0].After = ref(snap, review.SideBase)
		if !hasCode(review.ValidateStructure(bad), review.DiagAfterNotHead) {
			t.Fatal("expected after_not_head")
		}
	})

	t.Run("missing_intent_unknown", func(t *testing.T) {
		g := graphWithAssessments(snap, []review.Node{changeNode(snap, prov)}, nil)
		if g.IntentProvenance() != review.StatusUnknown {
			t.Fatalf("intent = %q", g.IntentProvenance())
		}

		intent := review.Node{
			ID:         "intent-1",
			Type:       review.NodeTypeIntent,
			Title:      "intent",
			Summary:    "unset",
			Provenance: provWithStatus(prov, review.StatusFact),
		}
		g2 := graphWithAssessments(snap, []review.Node{changeNode(snap, prov), intent}, nil)
		if !hasCode(review.ValidateStructure(g2), review.DiagIntentUnsettled) {
			t.Fatal("expected intent_unsettled when intent lacks task/spec link")
		}

		intent.Provenance = provWithStatus(prov, review.StatusUnknown)
		g3 := graphWithAssessments(snap, []review.Node{changeNode(snap, prov), intent}, nil)
		if hasCode(review.ValidateStructure(g3), review.DiagIntentUnsettled) {
			t.Fatal("UNKNOWN intent without spec should be allowed")
		}
	})

	t.Run("same_node_id_single_state", func(t *testing.T) {
		n := review.Node{
			ID:         "shared",
			Type:       review.NodeTypeChange,
			Title:      "one node",
			Summary:    "both sides",
			Before:     ref(snap, review.SideBase),
			After:      ref(snap, review.SideHead),
			Provenance: prov,
		}
		g := graphWithAssessments(snap, []review.Node{n}, nil)
		if diags := review.ValidateStructure(g); len(diags) != 0 {
			t.Fatalf("single node with two projections: %+v", diags)
		}
		dup := g
		dup.Nodes = append(dup.Nodes, review.Node{
			ID:         "shared",
			Type:       review.NodeTypeBehavior,
			Title:      "duplicate id",
			Summary:    "conflict",
			Provenance: prov,
		})
		if !hasCode(review.ValidateStructure(dup), review.DiagDuplicateNodeID) {
			t.Fatal("expected duplicate_node_id for second projection as separate node")
		}
	})

	t.Run("edge_endpoints", func(t *testing.T) {
		g := graphWithAssessments(snap, []review.Node{changeNode(snap, prov)}, []review.Edge{
			{
				ID:         "e1",
				FromID:     "missing",
				Relation:   review.Relation("relates"),
				ToID:       "change-1",
				Provenance: prov,
			},
		})
		if !hasCode(review.ValidateStructure(g), review.DiagEdgeMissingEndpoint) {
			t.Fatal("expected edge_missing_endpoint")
		}
	})
}

func changeNode(snap review.SnapshotRef, prov review.Provenance) review.Node {
	return review.Node{
		ID:         "change-1",
		Type:       review.NodeTypeChange,
		Title:      "change",
		Summary:    "edit",
		Before:     ref(snap, review.SideBase),
		After:      ref(snap, review.SideHead),
		Provenance: prov,
	}
}

func graphWithAssessments(snap review.SnapshotRef, nodes []review.Node, edges []review.Edge) review.Graph {
	assessments := make([]review.Assessment, 0, len(review.RequiredAssessmentDimensions()))
	for _, dim := range review.RequiredAssessmentDimensions() {
		assessments = append(assessments, review.Assessment{
			Dimension: dim,
			Status:    review.ImpactNotAnalyzed,
			Rationale: "not analyzed in fixture",
		})
	}
	return review.Graph{
		SchemaVersion: "1.0",
		GraphID:       "g1",
		Snapshot:      snap,
		Nodes:         nodes,
		Edges:         edges,
		Assessments:   assessments,
	}
}

func ref(snap review.SnapshotRef, side review.Side) *review.SourceRef {
	return &review.SourceRef{
		Snapshot:    snap,
		Side:        side,
		Path:        "src/Main.java",
		ContentHash: "hash",
	}
}

func provWithStatus(p review.Provenance, status review.ProvenanceStatus) review.Provenance {
	p.Status = status
	return p
}

func hasCode(diags []review.Diagnostic, code string) bool {
	for _, d := range diags {
		if d.Code == code {
			return true
		}
	}
	return false
}
