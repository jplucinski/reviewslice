package engine_test

import (
	"testing"
	"time"

	"github.com/jedrz/changegraph/internal/engine"
)

func TestSelectAuditSampleIsDeterministicAndBounded(t *testing.T) {
	candidates := []string{"c1", "c2", "c3", "c4", "c5", "c6", "c7", "c8", "c9", "c10"}
	s1 := engine.SelectAuditSample(candidates, 0.3, 42)
	s2 := engine.SelectAuditSample(candidates, 0.3, 42)
	if len(s1) != 3 {
		t.Fatalf("expected 3 sampled commits, got %d (%v)", len(s1), s1)
	}
	for i := range s1 {
		if s1[i] != s2[i] {
			t.Fatalf("expected deterministic sample: %v vs %v", s1, s2)
		}
	}
}

func TestValidateAndSummarizeAudits(t *testing.T) {
	bad := engine.AuditRecord{ID: "a1", HeadSHA: "h1", AuditorID: "jane", DefectFound: true, Cause: engine.CauseNone}
	if err := engine.ValidateAuditRecord(bad); err == nil {
		t.Fatalf("expected defect with CauseNone to be rejected")
	}

	records := []engine.AuditRecord{
		{ID: "a1", HeadSHA: "h1", MatchedClass: "refund_lib_swap", AuditorID: "jane", DefectFound: false, Cause: engine.CauseNone, RecordedAt: time.Now()},
		{ID: "a2", HeadSHA: "h2", MatchedClass: "refund_lib_swap", AuditorID: "jane", DefectFound: true, Cause: engine.CauseInadequateCheck, RecordedAt: time.Now()},
		{ID: "a3", HeadSHA: "h3", MatchedClass: "refund_lib_swap", AuditorID: "jane", DefectFound: true, Cause: engine.CauseWrongSpec, RecordedAt: time.Now()},
		{ID: "a4", HeadSHA: "h4", MatchedClass: "refund_lib_swap", AuditorID: "jane", DefectFound: false, Cause: engine.CauseNone, RecordedAt: time.Now()},
	}
	for _, r := range records {
		if err := engine.ValidateAuditRecord(r); err != nil {
			t.Fatalf("unexpected validation error for %+v: %v", r, err)
		}
	}

	summary := engine.SummarizeAudits(records)
	if summary.TotalAudited != 4 || summary.DefectsFound != 2 || summary.EscapeRate != 0.5 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
	if summary.ByCause[engine.CauseInadequateCheck] != 1 || summary.ByCause[engine.CauseWrongSpec] != 1 {
		t.Fatalf("unexpected cause breakdown: %+v", summary.ByCause)
	}
}
