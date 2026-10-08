package definition_test

import (
	"testing"
	"time"

	"github.com/jedrz/changegraph/internal/definition"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
)

func TestValidate(t *testing.T) {
	snap := review.SnapshotRef{
		RepoID:  "repo-1",
		BaseSHA: "base",
		HeadSHA: "head",
	}
	prov := review.Provenance{
		AuthorKind:    review.AuthorTool,
		AuthorID:      "tool",
		CreatedAt:     time.Date(2026, 10, 8, 12, 0, 0, 0, time.UTC),
		SchemaVersion: "1.0",
		Snapshot:      snap,
		Status:        review.StatusFact,
	}
	policy := definition.ReviewPolicy{PolicyVersion: "1.0"}
	catalog := source.NewMapCatalog(
		source.File{Side: review.SideBase, Path: "src/Main.java", ContentHash: "hash-base"},
		source.File{Side: review.SideHead, Path: "src/Main.java", ContentHash: "hash-head"},
	)

	t.Run("valid_graph", func(t *testing.T) {
		g := validGraph(snap, prov)
		if diags := definition.Validate(g, catalog, policy); len(diags) != 0 {
			t.Fatalf("Validate = %+v", diags)
		}
	})

	t.Run("edge_missing_endpoint", func(t *testing.T) {
		g := validGraph(snap, prov)
		g.Edges = []review.Edge{{
			ID:         "e1",
			FromID:     "missing",
			Relation:   review.Relation("relates"),
			ToID:       "change-1",
			Provenance: prov,
		}}
		if !hasCode(definition.Validate(g, catalog, policy), definition.DiagEdgeMissingEndpoint) {
			t.Fatal("expected edge_missing_endpoint")
		}
	})

	t.Run("wrong_source_hash", func(t *testing.T) {
		g := validGraph(snap, prov)
		g.Nodes[0].Before.ContentHash = "wrong"
		if !hasCode(definition.Validate(g, catalog, policy), definition.DiagSourceHashMismatch) {
			t.Fatal("expected source_hash_mismatch")
		}
	})

	t.Run("missing_dimension", func(t *testing.T) {
		g := validGraph(snap, prov)
		g.Assessments = g.Assessments[1:]
		if !hasCode(definition.Validate(g, catalog, policy), definition.DiagMissingAssessment) {
			t.Fatal("expected missing_assessment_dimension")
		}
	})

	t.Run("passed_without_execution", func(t *testing.T) {
		g := validGraph(snap, prov)
		g.Nodes = append(g.Nodes, review.Node{
			ID:         "ev-1",
			Type:       review.NodeTypeEvidence,
			Subtype:    string(review.OutcomePassed),
			Title:      "test run",
			Summary:    "",
			Provenance: prov,
		})
		if !hasCode(definition.Validate(g, catalog, policy), definition.DiagEvidencePassedNoExec) {
			t.Fatal("expected evidence_passed_without_execution")
		}
	})

	t.Run("hypothesis_allowed", func(t *testing.T) {
		g := validGraph(snap, prov)
		g.Nodes = append(g.Nodes, review.Node{
			ID:         "risk-1",
			Type:       review.NodeTypeRisk,
			Title:      "maybe",
			Summary:    "unproven",
			Provenance: provWithStatus(prov, review.StatusHypothesis),
		})
		if diags := definition.Validate(g, catalog, policy); len(diags) != 0 {
			t.Fatalf("hypothesis should remain valid: %+v", diags)
		}
	})

	t.Run("diagnostics_have_code_and_location", func(t *testing.T) {
		g := validGraph(snap, prov)
		g.Nodes[0].Before.ContentHash = "wrong"
		diags := definition.Validate(g, catalog, policy)
		for _, d := range diags {
			if d.Code == "" || d.Location == "" {
				t.Fatalf("diagnostic missing code/location: %+v", d)
			}
		}
	})
}

func validGraph(snap review.SnapshotRef, prov review.Provenance) review.Graph {
	assessments := make([]review.Assessment, 0, len(review.RequiredAssessmentDimensions()))
	for _, dim := range review.RequiredAssessmentDimensions() {
		assessments = append(assessments, review.Assessment{
			Dimension: dim,
			Status:    review.ImpactNotAnalyzed,
			Rationale: "fixture",
		})
	}
	return review.Graph{
		SchemaVersion: "1.0",
		GraphID:       "g1",
		Snapshot:      snap,
		Nodes: []review.Node{{
			ID:         "change-1",
			Type:       review.NodeTypeChange,
			Title:      "change",
			Summary:    "edit",
			Before:     ref(snap, review.SideBase, "hash-base"),
			After:      ref(snap, review.SideHead, "hash-head"),
			Provenance: prov,
		}},
		Assessments: assessments,
	}
}

func ref(snap review.SnapshotRef, side review.Side, hash string) *review.SourceRef {
	return &review.SourceRef{
		Snapshot:    snap,
		Side:        side,
		Path:        "src/Main.java",
		ContentHash: hash,
	}
}

func provWithStatus(p review.Provenance, status review.ProvenanceStatus) review.Provenance {
	p.Status = status
	return p
}

func hasCode(diags []definition.Diagnostic, code string) bool {
	for _, d := range diags {
		if d.Code == code {
			return true
		}
	}
	return false
}
