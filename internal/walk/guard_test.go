package walk_test

import (
	"testing"

	"github.com/jedrz/changegraph/internal/definition"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source/guard"
	"github.com/jedrz/changegraph/internal/walk"
)

func TestApplyGuardFindingsAttachesFactRiskNodes(t *testing.T) {
	snap := review.SnapshotRef{RepoID: "r1", BaseSHA: "aaa", HeadSHA: "bbb"}
	g := walk.BaseGraph(snap, []walk.Indexed{
		{Path: "src/test/java/RefundPropertyTest.java"},
	})
	findings := []guard.Finding{
		{
			Path:     "src/test/java/RefundPropertyTest.java",
			Code:     guard.ViolationTestDisabled,
			Category: definition.ProtectedVerificationTest,
			Detail:   "disabled-test markers increased from 0 to 1",
		},
		{
			Path:     "pom.xml",
			Code:     guard.ViolationBuildOrCI,
			Category: definition.ProtectedBuildCI,
			Detail:   "modifies build, dependency, or CI execution configuration",
		},
	}

	out := walk.ApplyGuardFindings(g, findings)
	var risks []review.Node
	for _, n := range out.Nodes {
		if n.Type == review.NodeTypeRisk {
			risks = append(risks, n)
		}
	}
	if len(risks) != 2 {
		t.Fatalf("expected 2 risk nodes, got %d", len(risks))
	}
	if risks[0].Provenance.AuthorKind != review.AuthorTool || risks[0].Provenance.Status != review.StatusFact {
		t.Fatalf("expected TOOL/FACT provenance, got %+v", risks[0].Provenance)
	}
	if risks[0].Subtype != string(guard.ViolationTestDisabled) {
		t.Fatalf("unexpected subtype %q", risks[0].Subtype)
	}
	targets := map[review.NodeID]review.NodeID{}
	for _, e := range out.Edges {
		if e.Relation == "escalates" {
			targets[e.FromID] = e.ToID
		}
	}
	if targets[risks[0].ID] != "f1" {
		t.Fatalf("expected first risk to target f1, got %q", targets[risks[0].ID])
	}
	if targets[risks[1].ID] != "ch" {
		t.Fatalf("expected non-java risk to target ch, got %q", targets[risks[1].ID])
	}
}
