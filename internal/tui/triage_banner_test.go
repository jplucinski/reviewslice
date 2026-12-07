package tui

import (
	"strings"
	"testing"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/walk"
)

func TestReviewScreenWithTriageEscalationOpensProtectedFileAndShowsBanner(t *testing.T) {
	snap := review.SnapshotRef{RepoID: "r1", BaseSHA: "a", HeadSHA: "b"}
	g := review.Graph{
		SchemaVersion: "1.0",
		Snapshot:      snap,
		Nodes: []review.Node{
			{ID: "ch", Type: review.NodeTypeChange, Title: "Optimize refunds", Summary: "Speed up refund totals"},
			{ID: "inv1", Type: review.NodeTypeInvariant, Title: "INV-4: idempotent refund", Summary: "Repeated refund request never triggers second payment"},
			{ID: "f1", Type: review.NodeTypeBehavior, Title: "src/main/java/RefundService.java", Summary: "Cache totals"},
			{ID: "f2", Type: review.NodeTypeBehavior, Title: "src/test/java/RefundPropertyTest.java", Summary: "Disabled idempotency property"},
			{ID: "r1", Type: review.NodeTypeRisk, Subtype: "test_disabled", Title: "test_disabled: src/test/java/RefundPropertyTest.java", Summary: "disabled-test markers increased from 0 to 1"},
		},
		Edges: []review.Edge{
			{ID: "e1", FromID: "r1", Relation: "escalates", ToID: "f2"},
		},
	}
	blobs := map[string]walk.Blob{
		"f1": {Before: "class RefundService {}\n", After: "class RefundService { int c; }\n"},
		"f2": {Before: "@Test void idempotent() {}\n", After: "@Disabled\n@Test void idempotent() {}\n"},
	}

	report := engine.TriageReport{
		Snapshot: snap,
		Outcome:  engine.TriageManualRequired,
		Escalations: []engine.EscalationReason{
			{Code: "test_disabled", Detail: "disabled-test markers increased from 0 to 1", Path: "src/test/java/RefundPropertyTest.java"},
		},
	}

	m := NewReview(g, blobs).WithTriage(report)
	if m.fileTitle() != "src/test/java/RefundPropertyTest.java" {
		t.Fatalf("expected escalated protected file selected, got %q", m.fileTitle())
	}
	if !m.risksOpen {
		t.Fatalf("expected risks column open for escalated file")
	}
	rendered := m.Render()
	if !strings.Contains(rendered, "EXCEPTION: manual review required") {
		t.Fatalf("missing exception banner in view:\n%s", rendered)
	}

	cel := m.CycleCategory(-1)
	rows := cel.listRows()
	foundInv := false
	for _, r := range rows {
		if strings.Contains(r, "INV-4: idempotent refund") {
			foundInv = true
		}
	}
	if !foundInv {
		t.Fatalf("expected invariant in Cel list rows, got %v", rows)
	}
}

func TestReviewScreenWithTriageAutoAcceptableStartsOnCel(t *testing.T) {
	g, blobs := walk.DemoReview()
	report := engine.TriageReport{
		Outcome:      engine.TriageAutoAcceptable,
		MatchedClass: "refund_lib_swap",
		AuthorizedBy: "owner:jane",
	}
	m := NewReview(g, blobs).WithTriage(report)
	if m.category != "Cel" {
		t.Fatalf("expected auto-acceptable review to open on Cel, got %q", m.category)
	}
	if !strings.Contains(m.Render(), "AUTHORIZED CLASS: refund_lib_swap") {
		t.Fatalf("missing authorized class banner:\n%s", m.Render())
	}
}
