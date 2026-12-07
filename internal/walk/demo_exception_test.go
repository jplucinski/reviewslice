package walk_test

import (
	"testing"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/walk"
)

func TestDemoExceptionReviewEscalatesDisabledPropertyTest(t *testing.T) {
	g, blobs, triage := walk.DemoExceptionReview()
	if triage.Outcome != engine.TriageManualRequired {
		t.Fatalf("expected manual_review_required, got %+v", triage)
	}
	if len(blobs) != 2 {
		t.Fatalf("expected 2 demo blobs, got %d", len(blobs))
	}
	hasInvariant := false
	hasGuardRisk := false
	for _, n := range g.Nodes {
		if n.Type == review.NodeTypeInvariant {
			hasInvariant = true
		}
		if n.Type == review.NodeTypeRisk && n.Subtype == "test_disabled" {
			hasGuardRisk = true
		}
	}
	if !hasInvariant || !hasGuardRisk {
		t.Fatalf("expected invariant (%v) and test_disabled risk (%v)", hasInvariant, hasGuardRisk)
	}
}
