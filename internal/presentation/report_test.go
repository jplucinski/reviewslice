package presentation_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/presentation"
	"github.com/jedrz/changegraph/internal/review"
)

const (
	fixtureHead   = "2222bbbb"
	otherHead     = "3333cccc"
	fixtureSecret = "sk-abcd1234wxyz"
	fixtureBearer = "supersecret1"
	fixtureCanary = "CANARY42"
)

func TestReport(t *testing.T) {
	formats := []presentation.ReportFormat{
		presentation.FormatMarkdown,
		presentation.FormatJSON,
		presentation.FormatCGL,
	}

	t.Run("identical_exports", func(t *testing.T) {
		for _, format := range formats {
			g, cov := reportFixture(fixtureHead, fixtureCreated)
			opts := reportOpts(format, false)
			ids := nodeIDs(g)
			first := renderReport(t, g, cov, opts)
			second := renderReport(t, g, cov, opts)
			if first != second {
				t.Fatalf("%s render is not byte-identical", format)
			}
			shuffled := reversedGraph(g)
			third := renderReport(t, shuffled, cov, opts)
			if first != third {
				t.Fatalf("%s order is not stable\nfirst:\n%s\nshuffled:\n%s", format, first, third)
			}
			if nodeIDs(g)[0] != ids[0] || len(nodeIDs(g)) != len(ids) {
				t.Fatalf("%s reordered the input graph", format)
			}
			if !strings.Contains(first, "exportVersion") || !strings.Contains(first, "1.2") {
				t.Fatalf("%s missing versioned export:\n%s", format, first)
			}
			if !strings.Contains(first, "policy-2026.1") || !strings.Contains(first, fixtureHead) {
				t.Fatalf("%s missing policy or snapshot:\n%s", format, first)
			}
		}
	})

	t.Run("omitted_timestamps", func(t *testing.T) {
		later := fixtureCreated.Add(48 * time.Hour)
		for _, format := range formats {
			g1, cov1 := reportFixture(fixtureHead, fixtureCreated)
			g2, cov2 := reportFixture(fixtureHead, later)
			kept1 := renderReport(t, g1, cov1, reportOpts(format, false))
			kept2 := renderReport(t, g2, cov2, reportOpts(format, false))
			if kept1 == kept2 {
				t.Fatalf("%s dropped timestamps that were not omitted", format)
			}
			if !strings.Contains(kept1, "createdAt") || !strings.Contains(kept1, fixtureCreated.Format(time.RFC3339)) {
				t.Fatalf("%s missing createdAt:\n%s", format, kept1)
			}
			omitted1 := renderReport(t, g1, cov1, reportOpts(format, true))
			omitted2 := renderReport(t, g2, cov2, reportOpts(format, true))
			if omitted1 != omitted2 {
				t.Fatalf("%s timestamps still change omitted export", format)
			}
			if strings.Contains(omitted1, "createdAt") || strings.Contains(omitted1, fixtureCreated.Format(time.RFC3339)) || strings.Contains(omitted1, later.Format(time.RFC3339)) {
				t.Fatalf("%s still contains a timestamp:\n%s", format, omitted1)
			}
		}
	})

	t.Run("before_after_questions_gaps_waiver", func(t *testing.T) {
		for _, format := range formats {
			g, cov := reportFixture(fixtureHead, fixtureCreated)
			out := renderReport(t, g, cov, reportOpts(format, false))
			for _, want := range []string{
				"before",
				"after",
				"Pay.java",
				"BASE",
				"HEAD",
				"Pay.capture",
				"open question on refunds",
				"UNKNOWN",
				"missing:1",
				"partial:1",
				"stale:1",
				"unknown:1",
				"integrations:not_analyzed",
				"runtime:unknown",
				"completeness:partial",
				"waiver",
				"waived",
				"operational limit",
				"not_run",
				"ev-failed",
				"ev-stale",
				"ev-passed",
			} {
				if !strings.Contains(out, want) {
					t.Fatalf("%s export missing %q\n%s", format, want, out)
				}
			}
		}
	})

	t.Run("escaped", func(t *testing.T) {
		for _, format := range formats {
			g, cov := reportFixture(fixtureHead, fixtureCreated)
			out := renderReport(t, g, cov, reportOpts(format, true))
			if strings.Contains(out, "linia 1\n") {
				t.Fatalf("%s left a raw newline in the export", format)
			}
			if !strings.Contains(out, `linia 1\n`) || !strings.Contains(out, `\"`) {
				t.Fatalf("%s did not escape quotes and newlines:\n%s", format, out)
			}
			switch format {
			case presentation.FormatJSON:
				if !strings.Contains(out, `\u003c`) {
					t.Fatalf("json did not escape html:\n%s", out)
				}
			case presentation.FormatMarkdown:
				if strings.Contains(out, "<script>") {
					t.Fatalf("markdown left raw html:\n%s", out)
				}
			case presentation.FormatCGL:
				if !strings.Contains(out, `\u{2014}`) {
					t.Fatalf("cgl did not escape non-ascii:\n%s", out)
				}
			}
		}
	})

	t.Run("redacted", func(t *testing.T) {
		for _, format := range formats {
			g, cov := reportFixture(fixtureHead, fixtureCreated)
			before := nodeSummaries(g)
			out := renderReport(t, g, cov, reportOpts(format, true))
			if nodeSummaries(g) != before {
				t.Fatal("RenderReport mutated graph text")
			}
			for _, secret := range []string{fixtureSecret, fixtureBearer, fixtureCanary, "Bearer " + fixtureBearer} {
				if strings.Contains(out, secret) {
					t.Fatalf("%s leaked %q\n%s", format, secret, out)
				}
			}
			if !strings.Contains(out, "REDACTED") {
				t.Fatalf("%s did not redact:\n%s", format, out)
			}
		}
	})

	t.Run("different_sha", func(t *testing.T) {
		for _, format := range formats {
			g1, cov1 := reportFixture(fixtureHead, fixtureCreated)
			g2, cov2 := reportFixture(otherHead, fixtureCreated)
			left := renderReport(t, g1, cov1, reportOpts(format, true))
			right := renderReport(t, g2, cov2, reportOpts(format, true))
			if left == right {
				t.Fatalf("%s export ignored a different head SHA", format)
			}
			if !strings.Contains(left, fixtureHead) || strings.Contains(left, otherHead) {
				t.Fatalf("%s lost the original head", format)
			}
			if !strings.Contains(right, otherHead) || strings.Contains(right, fixtureHead) {
				t.Fatalf("%s did not record the other head:\n%s", format, right)
			}
		}
	})

	t.Run("unsupported_schema", func(t *testing.T) {
		for _, format := range formats {
			g, cov := reportFixture(fixtureHead, fixtureCreated)
			g.SchemaVersion = "2.0"
			var buf bytes.Buffer
			err := presentation.RenderReport(&buf, g, cov, reportOpts(format, false))
			var api *review.Error
			if !errors.As(err, &api) || api.Code != review.CodeUnsupportedSchema {
				t.Fatalf("%s err = %v, want UNSUPPORTED_SCHEMA", format, err)
			}
			if buf.Len() != 0 {
				t.Fatalf("%s wrote %q on unsupported schema", format, buf.String())
			}
		}
	})

	t.Run("unknown_format", func(t *testing.T) {
		g, cov := reportFixture(fixtureHead, fixtureCreated)
		var buf bytes.Buffer
		err := presentation.RenderReport(&buf, g, cov, presentation.ReportOptions{Format: "yaml"})
		if !errors.Is(err, presentation.ErrUnknownFormat) {
			t.Fatalf("err = %v", err)
		}
		if buf.Len() != 0 {
			t.Fatalf("wrote %q for unknown format", buf.String())
		}
	})
}

var fixtureCreated = time.Date(2026, 10, 8, 12, 0, 0, 0, time.UTC)

func reportOpts(format presentation.ReportFormat, omit bool) presentation.ReportOptions {
	return presentation.ReportOptions{
		Format:         format,
		OmitTimestamps: omit,
		CanarySecrets:  []string{fixtureCanary},
	}
}

func renderReport(t *testing.T, g review.Graph, cov engine.CoverageReport, opts presentation.ReportOptions) string {
	t.Helper()
	var buf bytes.Buffer
	if err := presentation.RenderReport(&buf, g, cov, opts); err != nil {
		t.Fatalf("RenderReport(%s): %v", opts.Format, err)
	}
	if buf.Len() == 0 {
		t.Fatalf("RenderReport(%s) wrote nothing", opts.Format)
	}
	return buf.String()
}

func reportFixture(head string, created time.Time) (review.Graph, engine.CoverageReport) {
	snap := review.SnapshotRef{RepoID: "acme/payments", BaseSHA: "1111aaaa", HeadSHA: head}
	prov := review.Provenance{
		AuthorKind:    review.AuthorHuman,
		AuthorID:      "reviewer-1",
		CreatedAt:     created,
		SchemaVersion: "1.2",
		Status:        review.StatusFact,
		Snapshot:      snap,
	}
	unknown := prov
	unknown.Status = review.StatusUnknown
	ref := func(side review.Side, symbol review.SymbolID, end int, hash string) *review.SourceRef {
		return &review.SourceRef{
			Snapshot:    snap,
			Side:        side,
			Path:        "Pay.java",
			SymbolID:    symbol,
			StartLine:   10,
			EndLine:     end,
			ContentHash: hash,
		}
	}
	g := review.Graph{
		SchemaVersion: "1.2",
		GraphID:       "g-payment",
		Snapshot:      snap,
		Completeness:  "partial",
		Nodes: []review.Node{
			{
				ID:         "pay-change",
				Type:       review.NodeTypeChange,
				Title:      "Payment",
				Summary:    "linia 1\nlinia \"2\" <script> —",
				Provenance: prov,
			},
			{
				ID:         "capture",
				Type:       review.NodeTypeBehavior,
				Title:      "Capture",
				Summary:    fixtureSecret + " Bearer " + fixtureBearer,
				Before:     ref(review.SideBase, "", 20, "sha256:base"),
				After:      ref(review.SideHead, "Pay.capture", 28, "sha256:head"),
				Provenance: prov,
			},
			{
				ID:         "q-open",
				Type:       review.NodeTypeQuestion,
				Title:      "open question on refunds",
				Summary:    "note " + fixtureCanary + " end",
				Provenance: unknown,
			},
			{
				ID:         "waiver-1",
				Type:       review.NodeTypeDecision,
				Subtype:    "waived",
				Title:      "Waiver recorded",
				Summary:    "operational limit",
				Provenance: prov,
			},
			{ID: "ev-failed", Type: review.NodeTypeEvidence, Subtype: "failed", Title: "failed test", Provenance: prov},
			{ID: "ev-not-run", Type: review.NodeTypeEvidence, Subtype: "not_run", Title: "existing test", Provenance: prov},
			{ID: "ev-passed", Type: review.NodeTypeEvidence, Subtype: "passed", Title: "ran test", Provenance: prov},
			{ID: "ev-stale", Type: review.NodeTypeEvidence, Subtype: "stale", Title: "stale test", Provenance: prov},
		},
		Edges: []review.Edge{
			{ID: "e-impl", FromID: "capture", Relation: "implements", ToID: "pay-change", Provenance: prov},
			{ID: "e-q", FromID: "pay-change", Relation: "raises_question", ToID: "q-open", Provenance: prov},
			{ID: "e-ev", FromID: "ev-failed", Relation: "verifies", ToID: "capture", Provenance: prov},
		},
		Assessments: []review.Assessment{
			{Dimension: review.DimRuntime, Status: review.ImpactUnknown, Rationale: "runtime not known"},
			{Dimension: review.DimArchitecture, Status: review.ImpactUnaffected},
			{Dimension: review.DimData, Status: review.ImpactAffected},
			{Dimension: review.DimContracts, Status: review.ImpactAffected},
			{Dimension: review.DimIntegrations, Status: review.ImpactNotAnalyzed, Rationale: "integration gap"},
			{Dimension: review.DimBehavior, Status: review.ImpactAffected, Rationale: "capture changed"},
		},
	}
	pct := 25.0
	cov := engine.CoverageReport{
		Snapshot:             snap,
		PolicyVersion:        "policy-2026.1",
		Denominator:          4,
		Satisfied:            1,
		Partial:              1,
		Missing:              1,
		Stale:                1,
		Waived:               1,
		StrictPercent:        &pct,
		StrictCoverageLabel:  "25.0%",
		ReadinessOK:          false,
		UnknownApplicability: 1,
		ByDimension: map[review.AssessmentDimension]engine.CoverageBreakdown{
			review.DimBehavior: {Denominator: 2, Satisfied: 1, Waived: 1},
			review.DimRuntime:  {Denominator: 2, Missing: 1, Stale: 1},
		},
		ByCheckType: map[string]engine.CoverageBreakdown{
			"human_review": {Denominator: 1, Waived: 1},
			"test_run":     {Denominator: 1, Missing: 1},
		},
		HighRisk:        engine.CoverageBreakdown{Denominator: 1, Partial: 1},
		VisitedDistinct: 2,
		DeepestLevel:    "L2",
	}
	return g, cov
}

func reversedGraph(g review.Graph) review.Graph {
	out := g
	out.Nodes = append([]review.Node(nil), g.Nodes...)
	out.Edges = append([]review.Edge(nil), g.Edges...)
	out.Assessments = append([]review.Assessment(nil), g.Assessments...)
	reverseSlice(out.Nodes)
	reverseSlice(out.Edges)
	reverseSlice(out.Assessments)
	return out
}

func reverseSlice[T any](s []T) {
	for i, j := 0, len(s)-1; i < j; i, j = i+1, j-1 {
		s[i], s[j] = s[j], s[i]
	}
}

func nodeIDs(g review.Graph) []review.NodeID {
	ids := make([]review.NodeID, len(g.Nodes))
	for i, n := range g.Nodes {
		ids[i] = n.ID
	}
	return ids
}

func nodeSummaries(g review.Graph) string {
	var b strings.Builder
	for _, n := range g.Nodes {
		b.WriteString(string(n.ID))
		b.WriteByte('\n')
		b.WriteString(n.Summary)
		b.WriteByte('\n')
	}
	return b.String()
}
