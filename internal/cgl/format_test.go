package cgl_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jedrz/changegraph/internal/cgl"
	"github.com/jedrz/changegraph/internal/review"
)

func TestRoundTrip(t *testing.T) {
	t.Run("semantics", func(t *testing.T) {
		g := sampleGraph()
		text, err := cgl.Format(g)
		if err != nil {
			t.Fatalf("Format: %v", err)
		}
		doc, diags := cgl.Parse(text)
		if len(diags) != 0 {
			t.Fatalf("Parse diagnostics: %+v\nsource:\n%s", diags, text)
		}
		got, err := cgl.Compile(doc, cgl.ReviewDefinition{})
		if err != nil {
			t.Fatal(err)
		}
		if msg := semanticDiff(g, got); msg != "" {
			t.Fatalf("parse(format(graph)) semantics:\n%s\nsource:\n%s", msg, text)
		}
	})

	t.Run("stable_order", func(t *testing.T) {
		a := sampleGraph()
		b := sampleGraph()
		b.Nodes[0], b.Nodes[1], b.Nodes[2] = b.Nodes[2], b.Nodes[0], b.Nodes[1]
		b.Edges[0], b.Edges[1] = b.Edges[1], b.Edges[0]
		b.Assessments[0], b.Assessments[5] = b.Assessments[5], b.Assessments[0]

		left, err := cgl.Format(a)
		if err != nil {
			t.Fatal(err)
		}
		right, err := cgl.Format(b)
		if err != nil {
			t.Fatal(err)
		}
		if left != right {
			t.Fatalf("export order changed\nleft:\n%s\nright:\n%s", left, right)
		}
		capture := strings.Index(left, "behavior capture")
		refund := strings.Index(left, "behavior refund")
		if capture < 0 || refund < 0 || capture > refund {
			t.Fatalf("nodes not in id order:\n%s", left)
		}
	})

	t.Run("unsupported_version", func(t *testing.T) {
		g := sampleGraph()
		g.SchemaVersion = "2.0"
		text, err := cgl.Format(g)
		if err == nil {
			t.Fatal("expected unsupported schema error")
		}
		var api *review.Error
		if !errors.As(err, &api) || api.Code != review.CodeUnsupportedSchema {
			t.Fatalf("error = %v, want UNSUPPORTED_SCHEMA", err)
		}
		if text != "" || strings.Contains(text, "1.0") {
			t.Fatalf("rewrote unsupported version into %q", text)
		}
	})
}

func sampleGraph() review.Graph {
	snap := review.SnapshotRef{
		RepoID:  "acme/payments",
		BaseSHA: "1111aaaa",
		HeadSHA: "2222bbbb",
	}
	prov := review.Provenance{
		AuthorKind:    review.AuthorHuman,
		AuthorID:      "reviewer-1",
		CreatedAt:     time.Date(2026, 10, 8, 12, 0, 0, 0, time.UTC),
		SchemaVersion: "1.2",
		Status:        review.StatusFact,
		Snapshot:      snap,
	}
	return review.Graph{
		SchemaVersion: "1.2",
		GraphID:       "g-payment",
		Snapshot:      snap,
		Completeness:  "partial",
		Nodes: []review.Node{
			{
				ID:         "refund",
				Type:       review.NodeTypeBehavior,
				Title:      "Zwrot — \"częściowy\"",
				Provenance: prov,
			},
			{
				ID:         "pay-change",
				Type:       review.NodeTypeChange,
				Title:      "Płatność",
				Summary:    "linia 1\nlinia \"2\"",
				Provenance: prov,
			},
			{
				ID:         "capture",
				Type:       review.NodeTypeBehavior,
				Subtype:    "idempotent",
				Title:      "Capture",
				Summary:    "quote \" and slash \\ stay",
				Before:     &review.SourceRef{Side: review.SideBase, Path: "Pay.java", StartLine: 10, EndLine: 20, ContentHash: "sha256:base", Snapshot: snap},
				After:      &review.SourceRef{Side: review.SideHead, Path: "Pay.java", SymbolID: "Pay.capture", StartLine: 10, EndLine: 28, ContentHash: "sha256:head", Snapshot: snap},
				Provenance: prov,
			},
		},
		Edges: []review.Edge{
			{ID: "e2", FromID: "refund", Relation: "depends_on", ToID: "capture"},
			{ID: "e1", FromID: "capture", Relation: "implements", ToID: "pay-change"},
		},
		Assessments: []review.Assessment{
			{Dimension: review.DimRuntime, Status: review.ImpactUnknown},
			{Dimension: review.DimArchitecture, Status: review.ImpactUnaffected},
			{Dimension: review.DimData, Status: review.ImpactAffected},
			{Dimension: review.DimContracts, Status: review.ImpactAffected},
			{Dimension: review.DimIntegrations, Status: review.ImpactNotAnalyzed},
			{Dimension: review.DimBehavior, Status: review.ImpactAffected, Rationale: "dropped by grammar"},
		},
	}
}

func semanticDiff(want, got review.Graph) string {
	var b strings.Builder
	diff(&b, "schemaVersion", want.SchemaVersion, got.SchemaVersion)
	diff(&b, "graphId", string(want.GraphID), string(got.GraphID))
	diff(&b, "completeness", want.Completeness, got.Completeness)
	diff(&b, "snapshot", snapKey(want.Snapshot), snapKey(got.Snapshot))
	if len(want.Nodes) != len(got.Nodes) {
		diff(&b, "nodeCount", itoa(len(want.Nodes)), itoa(len(got.Nodes)))
	}
	byID := map[review.NodeID]review.Node{}
	for _, n := range got.Nodes {
		byID[n.ID] = n
	}
	for _, n := range want.Nodes {
		g, ok := byID[n.ID]
		if !ok {
			b.WriteString("missing node " + string(n.ID) + "\n")
			continue
		}
		p := "node " + string(n.ID) + " "
		diff(&b, p+"type", string(n.Type), string(g.Type))
		diff(&b, p+"subtype", n.Subtype, g.Subtype)
		diff(&b, p+"title", n.Title, g.Title)
		diff(&b, p+"summary", n.Summary, g.Summary)
		diff(&b, p+"before", refKey(n.Before), refKey(g.Before))
		diff(&b, p+"after", refKey(n.After), refKey(g.After))
		diff(&b, p+"provenance", provKey(n.Provenance), provKey(g.Provenance))
	}
	wantEdges := edgeSet(want.Edges)
	gotEdges := edgeSet(got.Edges)
	for e := range wantEdges {
		if !gotEdges[e] {
			b.WriteString("missing edge " + e + "\n")
		}
	}
	for e := range gotEdges {
		if !wantEdges[e] {
			b.WriteString("extra edge " + e + "\n")
		}
	}
	wantAssess := assessSet(want.Assessments)
	gotAssess := assessSet(got.Assessments)
	for a := range wantAssess {
		if !gotAssess[a] {
			b.WriteString("missing assessment " + a + "\n")
		}
	}
	for a := range gotAssess {
		if !wantAssess[a] {
			b.WriteString("extra assessment " + a + "\n")
		}
	}
	return b.String()
}

func diff(b *strings.Builder, name, want, got string) {
	if want != got {
		b.WriteString(name + " want " + strconvQuote(want) + " got " + strconvQuote(got) + "\n")
	}
}

func snapKey(s review.SnapshotRef) string {
	return string(s.RepoID) + "|" + s.BaseSHA + "|" + s.HeadSHA + "|" + s.DirtyContentHash
}

func refKey(r *review.SourceRef) string {
	if r == nil {
		return ""
	}
	return string(r.Side) + "|" + r.Path + "|" + string(r.SymbolID) + "|" + itoa(r.StartLine) + "|" + itoa(r.EndLine) + "|" + r.ContentHash + "|" + snapKey(r.Snapshot)
}

func provKey(p review.Provenance) string {
	created := ""
	if !p.CreatedAt.IsZero() {
		created = p.CreatedAt.UTC().Format(time.RFC3339)
	}
	return string(p.AuthorKind) + "|" + string(p.AuthorID) + "|" + created + "|" +
		string(p.RunID) + "|" + p.ModelID + "|" + p.PromptVersion + "|" +
		p.SchemaVersion + "|" + string(p.Status) + "|" + snapKey(p.Snapshot)
}

func edgeSet(edges []review.Edge) map[string]bool {
	out := make(map[string]bool, len(edges))
	for _, e := range edges {
		out[string(e.FromID)+" "+string(e.Relation)+" "+string(e.ToID)] = true
	}
	return out
}

func assessSet(items []review.Assessment) map[string]bool {
	out := make(map[string]bool, len(items))
	for _, a := range items {
		out[string(a.Dimension)+" "+string(a.Status)] = true
	}
	return out
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var d [20]byte
	i := len(d)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		i--
		d[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		d[i] = '-'
	}
	return string(d[i:])
}

func strconvQuote(s string) string {
	return `"` + s + `"`
}
