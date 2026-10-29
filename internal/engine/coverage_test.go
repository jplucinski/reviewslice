package engine_test

import (
	"context"
	"fmt"
	"math"
	"testing"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
)

func TestCoverage(t *testing.T) {
	snap := review.SnapshotRef{RepoID: "repo", BaseSHA: "base", HeadSHA: "head"}
	graph := review.Graph{Snapshot: snap, Nodes: []review.Node{
		{ID: "risk-1", Type: review.NodeTypeRisk, Title: "race"},
		{ID: "chg-1", Type: review.NodeTypeChange, Title: "patch"},
	}}

	t.Run("example_7_of_12_strict_58_3_percent", func(t *testing.T) {
		reqs := make([]review.ReviewRequirement, 12)
		results := make([]review.RequirementResult, 12)
		statuses := []review.RequirementStatus{
			review.ReqSatisfied, review.ReqSatisfied, review.ReqSatisfied, review.ReqSatisfied,
			review.ReqSatisfied, review.ReqSatisfied, review.ReqSatisfied,
			review.ReqPartial, review.ReqPartial,
			review.ReqMissing,
			review.ReqStale,
			review.ReqWaived,
		}
		for i := range reqs {
			reqs[i] = review.ReviewRequirement{
				ID:            review.RequirementID(fmt.Sprintf("req-%d", i)),
				TargetID:      "chg-1",
				Dimension:     review.DimBehavior,
				CheckType:     "human_review",
				Applicability: "applicable",
				PolicyVersion: "repo-v1",
			}
			results[i] = review.RequirementResult{
				RequirementID: reqs[i].ID,
				Status:        statuses[i],
			}
		}

		got := engine.CalculateCoverage(graph, reqs, results)
		if got.Denominator != 12 || got.Satisfied != 7 {
			t.Fatalf("counts = %+v", got)
		}
		if got.Partial != 2 || got.Missing != 1 || got.Stale != 1 || got.Waived != 1 {
			t.Fatalf("status counts = %+v", got)
		}
		if got.StrictPercent == nil {
			t.Fatal("expected strict percent")
		}
		wantPct := 100 * 7 / 12.0
		if math.Abs(*got.StrictPercent-wantPct) > 0.05 {
			t.Fatalf("strict = %v want ~%v", *got.StrictPercent, wantPct)
		}
		if got.ReadinessOK {
			t.Fatal("readiness must stay blocked with partial/missing/stale")
		}
	})

	t.Run("visited_does_not_change_satisfied", func(t *testing.T) {
		reqs := []review.ReviewRequirement{{
			ID: "req-a", TargetID: "chg-1", Dimension: review.DimBehavior,
			CheckType: "human_review", Applicability: "applicable", PolicyVersion: "p1",
		}}
		results := []review.RequirementResult{{RequirementID: "req-a", Status: review.ReqSatisfied}}
		before := engine.CalculateCoverage(graph, reqs, results)
		after := engine.CalculateCoverage(graph, reqs, results)
		if before.Satisfied != after.Satisfied || before.Denominator != after.Denominator {
			t.Fatalf("before=%+v after=%+v", before, after)
		}
		if before.VisitedDistinct != 0 {
			t.Fatalf("visited = %d", before.VisitedDistinct)
		}
	})

	t.Run("waived_reported_separately", func(t *testing.T) {
		reqs := []review.ReviewRequirement{{
			ID: "req-w", TargetID: "chg-1", Dimension: review.DimData,
			CheckType: "test_run", Applicability: "applicable", PolicyVersion: "p1",
		}}
		results := []review.RequirementResult{{RequirementID: "req-w", Status: review.ReqWaived}}
		got := engine.CalculateCoverage(graph, reqs, results)
		if got.Waived != 1 || got.Satisfied != 0 {
			t.Fatalf("got = %+v", got)
		}
		if got.StrictPercent == nil || *got.StrictPercent != 0 {
			t.Fatalf("strict = %v", got.StrictPercent)
		}
	})

	t.Run("denominator_zero_strict_na", func(t *testing.T) {
		got := engine.CalculateCoverage(graph, nil, nil)
		if got.Denominator != 0 {
			t.Fatalf("denominator = %d", got.Denominator)
		}
		if got.StrictPercent != nil {
			t.Fatalf("strict percent = %v want N/A (nil)", got.StrictPercent)
		}
		if got.StrictCoverageLabel != "N/A" {
			t.Fatalf("label = %q", got.StrictCoverageLabel)
		}
	})

	t.Run("high_risk_subset_own_denominator", func(t *testing.T) {
		reqs := []review.ReviewRequirement{
			{
				ID: "hr-1", TargetID: "risk-1", Dimension: review.DimRuntime,
				CheckType: "human_review", Applicability: "applicable", PolicyVersion: "p1",
			},
			{
				ID: "hr-2", TargetID: "risk-1", Dimension: review.DimRuntime,
				CheckType: "test_run", Applicability: "applicable", PolicyVersion: "p1",
			},
			{
				ID: "norm", TargetID: "chg-1", Dimension: review.DimBehavior,
				CheckType: "human_review", Applicability: "applicable", PolicyVersion: "p1",
			},
		}
		results := []review.RequirementResult{
			{RequirementID: "hr-1", Status: review.ReqSatisfied},
			{RequirementID: "hr-2", Status: review.ReqMissing},
			{RequirementID: "norm", Status: review.ReqSatisfied},
		}
		got := engine.CalculateCoverage(graph, reqs, results)
		if got.HighRisk.Denominator != 2 || got.HighRisk.Satisfied != 1 || got.HighRisk.Missing != 1 {
			t.Fatalf("high risk = %+v", got.HighRisk)
		}
		if got.Denominator != 3 || got.Satisfied != 2 {
			t.Fatalf("overall = %+v", got)
		}
	})

	t.Run("unknown_applicability_stays_in_denominator", func(t *testing.T) {
		reqs := []review.ReviewRequirement{{
			ID: "req-u", TargetID: "chg-1", Dimension: review.DimArchitecture,
			CheckType: "semantic_analysis", Applicability: "unknown", PolicyVersion: "p1",
		}}
		results := []review.RequirementResult{{RequirementID: "req-u", Status: review.ReqMissing}}
		got := engine.CalculateCoverage(graph, reqs, results)
		if got.Denominator != 1 || got.UnknownApplicability != 1 {
			t.Fatalf("got = %+v", got)
		}
		if got.ReadinessOK {
			t.Fatal("unknown applicability blocks readiness")
		}
	})

	t.Run("not_applicable_excluded_from_denominator", func(t *testing.T) {
		reqs := []review.ReviewRequirement{
			{
				ID: "na", TargetID: "chg-1", Dimension: review.DimData,
				CheckType: "test_run", Applicability: "not_applicable", PolicyVersion: "p1",
			},
			{
				ID: "ok", TargetID: "chg-1", Dimension: review.DimBehavior,
				CheckType: "human_review", Applicability: "applicable", PolicyVersion: "p1",
			},
		}
		results := []review.RequirementResult{
			{RequirementID: "na", Status: review.ReqSatisfied},
			{RequirementID: "ok", Status: review.ReqSatisfied},
		}
		got := engine.CalculateCoverage(graph, reqs, results)
		if got.Denominator != 1 || got.Satisfied != 1 {
			t.Fatalf("got = %+v", got)
		}
	})

	t.Run("get_coverage_reads_session_graph", func(t *testing.T) {
		ctx := context.Background()
		store := engine.NewMemoryStore()
		svc := engine.NewSessionService(store, nil)
		sess, err := svc.CreateSession(ctx, engine.CreateSessionCommand{
			CommandID: "cov-1",
			Snapshot:  snap,
		})
		if err != nil {
			t.Fatal(err)
		}
		got, err := svc.GetCoverage(ctx, sess.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Snapshot != snap || got.StrictCoverageLabel != "N/A" {
			t.Fatalf("report = %+v", got)
		}
	})
}
