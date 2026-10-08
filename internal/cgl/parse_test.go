package cgl_test

import (
	"strings"
	"testing"

	"github.com/jedrz/changegraph/internal/cgl"
	"github.com/jedrz/changegraph/internal/review"
)

const canonicalPayment = `cgl 1
change pay-change {
  metadata {
    graphId "g-payment-canonical"
    schemaVersion "1.0"
    policyVersion "payments-v1"
    completeness "partial"
  }
  intent pay-intent {
    title "Safe retries for payment capture"
    summary "Retry storms must not double-charge; partial refunds surface clearly."
  }
  behavior capture {
    title "Capture payment"
    summary "Idempotent capture; handles concurrent client retries."
    flow [ "validate idempotency key" "call processor capture" "persist status" ]
  }
  behavior refund-partial {
    title "Partial refund failure"
    summary "Processor may accept partial amount; errors mapped to user-visible state."
  }
  invariant uniq-merchant-ref {
    title "Unique (tenant_id, merchant_ref)"
    summary "Violations raise data integrity error before capture."
  }
  implementation pay-svc {
    title "PaymentService"
    summary "Spring service orchestrating capture/refund."
  }
  evidence test-concurrent {
    kind test
    outcome PASSED
    executionId "ci-job-8842"
    sourceRefs {
      path "src/test/java/PaymentConcurrencyTest.java"
      side HEAD
      startLine 1
      endLine 120
      contentHash "sha256:concurrent-test…"
      snapshot { repoId "acme/payments" baseSha "1111aaaa" headSha "2222bbbb" }
    }
  }
  evidence test-wrong-snap {
    kind test
    outcome STALE
    executionId "ci-job-7700"
  }
  risk double-capture { title "Double capture on retry" }
  assess {
    behavior affected
    architecture unaffected
    data affected
    contracts affected
    integrations affected
    runtime affected
  }
  review payments-v1 {
    require human_review
    require test_run
    depth deep
    actual test_run satisfied
  }
  pay-intent motivates pay-change
  capture depends_on uniq-merchant-ref
  pay-svc implements capture
  pay-svc implements refund-partial
  test-concurrent verifies capture
  uniq-merchant-ref constrains capture
  double-capture contradicts capture
  pay-svc traces_to capture
}
`

func TestParse(t *testing.T) {
	t.Run("canonical_payment", func(t *testing.T) {
		doc, diags := cgl.Parse(canonicalPayment)
		if len(diags) != 0 {
			t.Fatalf("Parse diagnostics: %+v", diags)
		}
		g, err := cgl.Compile(doc, cgl.ReviewDefinition{PolicyVersion: "payments-v1"})
		if err != nil {
			t.Fatal(err)
		}
		if g.GraphID != review.GraphID("g-payment-canonical") {
			t.Fatalf("graphId = %q", g.GraphID)
		}
		if g.SchemaVersion != "1.0" {
			t.Fatalf("schemaVersion = %q", g.SchemaVersion)
		}
		if g.Completeness != "partial" {
			t.Fatalf("completeness = %q", g.Completeness)
		}

		wantNodes := []review.NodeID{
			"pay-change", "pay-intent", "capture", "refund-partial", "uniq-merchant-ref",
			"pay-svc", "test-concurrent", "test-wrong-snap", "double-capture",
		}
		if !sameNodeIDs(g.Nodes, wantNodes) {
			t.Fatalf("nodes = %v", nodeIDs(g.Nodes))
		}

		wantEdges := []struct {
			from, rel, to string
		}{
			{"pay-intent", "motivates", "pay-change"},
			{"capture", "depends_on", "uniq-merchant-ref"},
			{"pay-svc", "implements", "capture"},
			{"pay-svc", "implements", "refund-partial"},
			{"test-concurrent", "verifies", "capture"},
			{"uniq-merchant-ref", "constrains", "capture"},
			{"double-capture", "contradicts", "capture"},
			{"pay-svc", "traces_to", "capture"},
		}
		if !sameEdges(g.Edges, wantEdges) {
			t.Fatalf("edges = %v", edgeTriples(g.Edges))
		}

		if len(g.Assessments) != 6 {
			t.Fatalf("assessments = %d", len(g.Assessments))
		}
	})

	t.Run("unknown_keyword", func(t *testing.T) {
		src := `cgl 1
change ch {
  import "evil.sh"
}
`
		_, diags := cgl.Parse(src)
		d := findDiag(diags, cgl.CodeUnknownKeyword)
		if d == nil {
			t.Fatalf("expected unknown_keyword, got %+v", diags)
		}
		if d.Line != 3 || d.Column < 1 {
			t.Fatalf("location = line %d col %d", d.Line, d.Column)
		}
	})

	t.Run("duplicate_id", func(t *testing.T) {
		src := `cgl 1
change ch {
  intent dup { title "a" }
  behavior dup { title "b" }
}
`
		_, diags := cgl.Parse(src)
		if findDiag(diags, cgl.CodeDuplicateID) == nil {
			t.Fatalf("expected duplicate_id, got %+v", diags)
		}
	})

	t.Run("depth_limit_exceeded", func(t *testing.T) {
		var b strings.Builder
		b.WriteString("cgl 1\nchange ch {\n  behavior b {\n")
		for i := 0; i < 34; i++ {
			b.WriteString("    nested {\n")
		}
		b.WriteString("      title \"deep\"\n")
		for i := 0; i < 34; i++ {
			b.WriteString("    }\n")
		}
		b.WriteString("  }\n}\n")
		_, diags := cgl.Parse(b.String())
		if findDiag(diags, cgl.CodeDepthLimitExceeded) == nil {
			t.Fatalf("expected depth_limit_exceeded, got %+v", diags)
		}
	})

	t.Run("parser_does_not_execute_input", func(t *testing.T) {
		src := `cgl 1
change ch {
  exec "rm -rf /"
}
`
		_, diags := cgl.Parse(src)
		if findDiag(diags, cgl.CodeUnknownKeyword) == nil {
			t.Fatalf("exec must be rejected with diagnostic, got %+v", diags)
		}
	})
}

func findDiag(diags []cgl.Diagnostic, code string) *cgl.Diagnostic {
	for i := range diags {
		if diags[i].Code == code {
			return &diags[i]
		}
	}
	return nil
}

func nodeIDs(nodes []review.Node) []review.NodeID {
	out := make([]review.NodeID, len(nodes))
	for i, n := range nodes {
		out[i] = n.ID
	}
	return out
}

func sameNodeIDs(nodes []review.Node, want []review.NodeID) bool {
	if len(nodes) != len(want) {
		return false
	}
	seen := make(map[review.NodeID]bool, len(want))
	for _, id := range want {
		seen[id] = true
	}
	for _, n := range nodes {
		if !seen[n.ID] {
			return false
		}
	}
	return true
}

func edgeTriples(edges []review.Edge) []string {
	out := make([]string, len(edges))
	for i, e := range edges {
		out[i] = string(e.FromID) + " " + string(e.Relation) + " " + string(e.ToID)
	}
	return out
}

func sameEdges(edges []review.Edge, want []struct {
	from, rel, to string
}) bool {
	if len(edges) != len(want) {
		return false
	}
	seen := make(map[string]bool, len(want))
	for _, w := range want {
		seen[w.from+" "+w.rel+" "+w.to] = true
	}
	for _, e := range edges {
		key := string(e.FromID) + " " + string(e.Relation) + " " + string(e.ToID)
		if !seen[key] {
			return false
		}
	}
	return true
}

func FuzzParse(f *testing.F) {
	f.Add("cgl 1\nchange ch { title \"x\" }\n")
	f.Add(canonicalPayment)
	f.Fuzz(func(t *testing.T, data string) {
		if len(data) > 256<<10 {
			return
		}
		_, _ = cgl.Parse(data)
	})
}
