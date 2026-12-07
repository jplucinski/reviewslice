package walk

import (
	"github.com/jedrz/changegraph/internal/definition"
	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source/guard"
)

// DemoExceptionReview builds a self-contained refund-service fixture illustrating
// review by exception: a performance change that also disabled a protected property test.
func DemoExceptionReview() (review.Graph, map[string]Blob, engine.TriageReport) {
	snap := review.SnapshotRef{RepoID: "demo-refund", BaseSHA: "base-refund", HeadSHA: "head-refund"}
	pol, _ := definition.CompilePolicy(`review refund-v1 {
  protected verification_test "src/test/java/**"
  class refund_perf {
    allow "src/main/java/com/acme/refund/**"
    forbid data
    reversibility irreversible
    require property_check
    authorizedBy "owner:payments-lead"
    authorizedAt "2026-12-07"
  }
}`)

	changed := []guard.ChangedFile{
		{
			Path:   "src/main/java/com/acme/refund/RefundService.java",
			Before: "class RefundService {\n  int refunded(String id) { return store.sum(id); }\n}\n",
			After:  "class RefundService {\n  int refunded(String id) { return cache.computeIfAbsent(id, store::sum); }\n}\n",
		},
		{
			Path:   "src/test/java/com/acme/refund/RefundPropertyTest.java",
			Before: "class RefundPropertyTest {\n  @Test void repeatedRefundDoesNotPayTwice() {\n    assertEquals(1, ledger.payments());\n  }\n}\n",
			After:  "class RefundPropertyTest {\n  @Disabled(\"flaky under cache\")\n  @Test void repeatedRefundDoesNotPayTwice() {\n    assertEquals(1, ledger.payments());\n  }\n}\n",
		},
	}

	findings := guard.Inspect(changed, pol)
	g := BaseGraph(snap, []Indexed{
		{Path: changed[0].Path},
		{Path: changed[1].Path},
	})
	prov := review.Provenance{
		AuthorKind:    review.AuthorTool,
		AuthorID:      "demo",
		SchemaVersion: "1.0",
		Snapshot:      snap,
		Status:        review.StatusFact,
	}
	g.Nodes = append(g.Nodes,
		review.Node{
			ID:         "inv-1",
			Type:       review.NodeTypeInvariant,
			Title:      "INV-1: Cumulative refunds never exceed original charge",
			Summary:    "Domain property approved by payments owner; enforced by property_check.",
			Provenance: prov,
		},
		review.Node{
			ID:         "inv-4",
			Type:       review.NodeTypeInvariant,
			Title:      "INV-4: Repeated refund request never triggers a second payment",
			Summary:    "Idempotency guarantee checked by RefundPropertyTest.",
			Provenance: prov,
		},
	)
	g = ApplyGuardFindings(g, findings)

	blobs := map[string]Blob{
		"f1": {Before: changed[0].Before, After: changed[0].After},
		"f2": {Before: changed[1].Before, After: changed[1].After},
	}

	triage := engine.TriageChange(engine.TriageInput{
		Snapshot:      snap,
		Policy:        pol,
		ChangedPaths:  []string{changed[0].Path, changed[1].Path},
		Graph:         g,
		GuardFindings: findings,
	})
	return g, blobs, triage
}
