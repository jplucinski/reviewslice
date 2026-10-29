package analysis

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/jedrz/changegraph/internal/definition"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
)

func TestInterpret(t *testing.T) {
	snap := review.SnapshotRef{RepoID: "acme/payments", BaseSHA: "1111aaaa", HeadSHA: "2222bbbb"}
	baseRef := review.SourceRef{Snapshot: snap, Side: review.SideBase, Path: "src/PaymentService.java", ContentHash: "hash-base"}
	headRef := review.SourceRef{Snapshot: snap, Side: review.SideHead, Path: "src/PaymentService.java", ContentHash: "hash-head"}
	facts := source.FactBatch{
		SchemaVersion: source.SchemaVersion,
		Snapshot:      snap,
		Facts: []source.Fact{
			fact("diff", "method", "PaymentService.refund", "changed", "refund", source.CertaintyFact, headRef),
			fact("diff", "call", "PaymentService.refund->Processor.refund", "removed", "Processor.refund", source.CertaintyFact, baseRef),
		},
	}
	pkg := ContextPackage{
		Snapshot: snap,
		Facts:    facts,
		Sources: []SourceSlice{
			{Ref: baseRef, Coverage: CoverageFull, Text: "void refund() { processor.refund(); }"},
			{Ref: headRef, Coverage: CoverageFull, Text: "void refund() { /* partial failure mapped */ }"},
		},
	}
	spec := definition.ReviewDefinition{
		ID:    "payments-v1",
		Depth: "deep",
		Rules: []definition.Rule{{Dimension: "behavior", Checks: []definition.CheckType{definition.CheckSemanticAnalysis}}},
	}

	t.Run("refund_partial_failure", func(t *testing.T) {
		client := &scriptedClient{content: mustInterpretJSON(t, interpretation{
			Behavior: interpretBehavior{
				ID: "refund-partial", Title: "Partial refund failure", Summary: "Processor may accept a partial amount.",
				Before: baseRef, After: headRef,
			},
			Impact:   interpretImpact{Dimension: "behavior", Status: "affected", Rationale: "refund method changed"},
			Question: interpretQuestion{ID: "refund-q", Title: "Which partial amounts are user-visible?"},
			Intent:   interpretIntent{Title: "Safe retries for payment capture", Summary: "Partial refunds surface clearly."},
		}), finish: "stop"}
		got, err := NewService(client).Interpret(context.Background(), facts, pkg, spec)
		if err != nil {
			t.Fatal(err)
		}
		behavior := findNode(got.Graph, review.NodeTypeBehavior)
		if behavior == nil || behavior.ID != "refund-partial" || behavior.Before == nil || behavior.After == nil {
			t.Fatalf("behavior = %#v", behavior)
		}
		if behavior.Before.Side != review.SideBase || behavior.After.Side != review.SideHead {
			t.Fatalf("sides before=%s after=%s", behavior.Before.Side, behavior.After.Side)
		}
		if behavior.Before.ContentHash != "hash-base" || behavior.After.ContentHash != "hash-head" {
			t.Fatalf("projection hashes = %s %s", behavior.Before.ContentHash, behavior.After.ContentHash)
		}
		if findNode(got.Graph, review.NodeTypeQuestion) == nil {
			t.Fatal("missing question")
		}
		if statusOf(got.Graph, "behavior") != review.ImpactAffected {
			t.Fatalf("impact = %s", statusOf(got.Graph, "behavior"))
		}
		intent := findNode(got.Graph, review.NodeTypeIntent)
		if intent == nil || intent.Provenance.Status != review.StatusHypothesis || intent.Title == "" {
			t.Fatalf("intent = %#v", intent)
		}
		if !allAgent(got.Graph) {
			t.Fatalf("provenance = %#v", got.Graph.Nodes)
		}
		if _, diags := got.Validate(); len(diags) != 0 {
			t.Fatalf("validate = %#v", diags)
		}
	})

	t.Run("intent_without_spec", func(t *testing.T) {
		client := &scriptedClient{content: mustInterpretJSON(t, interpretation{
			Behavior: interpretBehavior{ID: "refund-partial", Title: "Partial refund failure", Before: baseRef, After: headRef},
			Impact:   interpretImpact{Dimension: "behavior", Status: "affected"},
			Intent:   interpretIntent{Title: "invented goal", Summary: "the model guessed"},
		}), finish: "stop"}
		got, err := NewService(client).Interpret(context.Background(), facts, pkg, definition.ReviewDefinition{})
		if err != nil {
			t.Fatal(err)
		}
		intent := findNode(got.Graph, review.NodeTypeIntent)
		if intent == nil || intent.Provenance.Status != review.StatusUnknown || intent.Title != "" || intent.Summary != "" {
			t.Fatalf("intent = %#v", intent)
		}
	})

	t.Run("no_context_unknown", func(t *testing.T) {
		client := &scriptedClient{content: mustInterpretJSON(t, interpretation{
			Behavior: interpretBehavior{ID: "refund-partial", Title: "Partial refund failure", Summary: "invented"},
			Impact:   interpretImpact{Dimension: "behavior", Status: "unaffected"},
		}), finish: "stop"}
		got, err := NewService(client).Interpret(context.Background(), source.FactBatch{Snapshot: snap}, ContextPackage{Snapshot: snap}, spec)
		if err != nil {
			t.Fatal(err)
		}
		behavior := findNode(got.Graph, review.NodeTypeBehavior)
		if behavior == nil || behavior.Provenance.Status != review.StatusUnknown || behavior.Title != "" || behavior.Summary != "" {
			t.Fatalf("behavior = %#v", behavior)
		}
		if behavior.Before != nil || behavior.After != nil {
			t.Fatal("contextless behavior has projections")
		}
		for _, a := range got.Graph.Assessments {
			if a.Status == review.ImpactUnaffected || a.Status == review.ImpactAffected {
				t.Fatalf("assessment without context: %#v", a)
			}
		}
		if !allAgent(got.Graph) {
			t.Fatal("expected AGENT provenance")
		}
	})

	t.Run("unaffected_requires_analysis", func(t *testing.T) {
		client := &scriptedClient{content: mustInterpretJSON(t, interpretation{
			Behavior: interpretBehavior{ID: "refund-partial", Before: baseRef, After: headRef},
			Impact:   interpretImpact{Dimension: "architecture", Status: "unaffected"},
		}), finish: "stop"}
		got, err := NewService(client).Interpret(context.Background(), facts, pkg, spec)
		if err != nil {
			t.Fatal(err)
		}
		if statusOf(got.Graph, "architecture") != review.ImpactNotAnalyzed {
			t.Fatalf("architecture = %s", statusOf(got.Graph, "architecture"))
		}
	})

	t.Run("incomplete", func(t *testing.T) {
		client := &scriptedClient{finish: "length"}
		_, err := NewService(client).Interpret(context.Background(), facts, pkg, spec)
		if !errors.Is(err, ErrIncomplete) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("canceled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		client := &scriptedClient{content: "{}", finish: "stop"}
		_, err := NewService(client).Interpret(ctx, facts, pkg, spec)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v", err)
		}
		if client.called != 0 {
			t.Fatalf("Analyze calls = %d", client.called)
		}
	})
}

func mustInterpretJSON(t *testing.T, doc interpretation) string {
	t.Helper()
	doc.SchemaVersion = source.SchemaVersion
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func findNode(g review.Graph, typ review.NodeType) *review.Node {
	for i := range g.Nodes {
		if g.Nodes[i].Type == typ {
			return &g.Nodes[i]
		}
	}
	return nil
}

func statusOf(g review.Graph, dim string) review.ImpactStatus {
	for _, a := range g.Assessments {
		if string(a.Dimension) == dim {
			return a.Status
		}
	}
	return ""
}

func allAgent(g review.Graph) bool {
	for _, n := range g.Nodes {
		if n.Provenance.AuthorKind != review.AuthorAgent {
			return false
		}
	}
	for _, e := range g.Edges {
		if e.Provenance.AuthorKind != review.AuthorAgent {
			return false
		}
	}
	return len(g.Nodes) > 0
}
