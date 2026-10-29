package eval_test

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/jedrz/changegraph/internal/eval"
)

func TestQuality(t *testing.T) {
	ctx := context.Background()
	thresholds := eval.QualityThresholds{MinPrecision: 0.95, MinRecall: 0.85}

	gold := eval.GoldDataset{
		DatasetVersion: 1,
		Cases: []eval.GoldCase{
			{
				ID: "dev-1", Split: "validation", Visibility: "metrics",
				Claims: []eval.GoldClaim{
					{ID: "c1", Evaluable: true, ExpectedVerdict: eval.VerdictSupported, Role: eval.RoleFact},
					{ID: "c2", Evaluable: true, ExpectedVerdict: eval.VerdictUnsupported, Role: eval.RoleFact},
				},
				Impacts: []eval.GoldImpact{
					{ID: "i1", Important: true, Dimension: "runtime"},
					{ID: "i2", Important: true, Dimension: "behavior"},
				},
			},
			{
				ID: "ex-1", Split: "development", Visibility: "examples",
			},
			{
				ID: "ho-1", Split: "held-out", Visibility: "restricted",
				Claims: []eval.GoldClaim{{ID: "secret", Evaluable: true, ExpectedVerdict: eval.VerdictSupported}},
			},
		},
	}

	repsFor := func(caseID string, correctClaims bool) []eval.CaseRepetition {
		out := make([]eval.CaseRepetition, eval.RepetitionsPerCase)
		for i := range out {
			claims := []eval.PredictedClaim{
				{ClaimID: "c1", Verdict: eval.VerdictUnsupported, Role: eval.RoleFact},
				{ClaimID: "c2", Verdict: eval.VerdictUnsupported, Role: eval.RoleFact},
			}
			if correctClaims {
				claims = []eval.PredictedClaim{
					{ClaimID: "c1", Verdict: eval.VerdictSupported, Role: eval.RoleFact},
					{ClaimID: "c2", Verdict: eval.VerdictUnsupported, Role: eval.RoleFact},
				}
			}
			out[i] = eval.CaseRepetition{
				CaseID:           caseID,
				Repetition:       i + 1,
				Claims:           claims,
				Impacts:          []eval.PredictedImpact{{ImpactID: "i1", Detected: true}, {ImpactID: "i2", Detected: false, UnknownRationale: "needs human check"}},
				PromptTokens:     100,
				CompletionTokens: 40,
				CostMicros:       2500,
				LatencyMs:        120,
			}
		}
		return out
	}

	t.Run("report_records_versions_cost_and_metrics", func(t *testing.T) {
		run := eval.EvaluationRun{
			RunID:          "run-1",
			DatasetVersion: 1,
			Split:          "validation",
			ModelID:        "model-a",
			PromptVersion:  "prompt-v3",
			SchemaVersion:  "schema-v2",
			PromptCaseIDs:  []string{"ex-1"},
			Repetitions:    repsFor("dev-1", true),
		}
		got, err := eval.Evaluate(ctx, run, gold)
		if err != nil {
			t.Fatal(err)
		}
		if got.ModelID != "model-a" || got.PromptVersion != "prompt-v3" || got.SchemaVersion != "schema-v2" {
			t.Fatalf("versions = %+v", got)
		}
		if got.TotalPromptTokens != 300 || got.TotalCompletionTokens != 120 || got.TotalCostMicros != 7500 {
			t.Fatalf("cost/tokens = %+v", got)
		}
		if got.Precision.Numerator != 6 || got.Precision.Denominator != 6 || got.Precision.Value != 1 {
			t.Fatalf("precision = %+v", got.Precision)
		}
		if got.Recall.Numerator != 3 || got.Recall.Denominator != 6 {
			t.Fatalf("recall = %+v", got.Recall)
		}
		if got.RepetitionsPerCase != eval.RepetitionsPerCase {
			t.Fatalf("repetitions = %d", got.RepetitionsPerCase)
		}
	})

	t.Run("held_out_not_in_prompt", func(t *testing.T) {
		run := eval.EvaluationRun{
			RunID:          "run-ho",
			DatasetVersion: 1,
			Split:          "validation",
			ModelID:        "model-a",
			PromptVersion:  "p1",
			SchemaVersion:  "s1",
			PromptCaseIDs:  []string{"ho-1"},
			Repetitions:    repsFor("dev-1", true),
		}
		_, err := eval.Evaluate(ctx, run, gold)
		if !errors.Is(err, eval.ErrHeldOutInPrompt) {
			t.Fatalf("err = %v", err)
		}
		eligible := eval.PromptEligibleCases(gold)
		for _, c := range eligible {
			if c.Split == "held-out" || c.Visibility != "examples" {
				t.Fatalf("eligible = %+v", c)
			}
		}
	})

	t.Run("requires_three_repetitions_per_case", func(t *testing.T) {
		reps := repsFor("dev-1", true)
		reps = reps[:2]
		run := eval.EvaluationRun{
			RunID:          "run-rep",
			DatasetVersion: 1,
			Split:          "validation",
			ModelID:        "model-a",
			PromptVersion:  "p1",
			SchemaVersion:  "s1",
			PromptCaseIDs:  []string{"ex-1"},
			Repetitions:    reps,
		}
		_, err := eval.Evaluate(ctx, run, gold)
		if !errors.Is(err, eval.ErrInvalidRepetitions) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("routing_picks_cheapest_model_meeting_thresholds", func(t *testing.T) {
		candidates := []eval.ModelProfile{
			{ModelID: "premium", CostPer1MPromptTokens: 5000, CostPer1MCompletionTokens: 5000, ValidationPrecision: 0.99, ValidationRecall: 0.99},
			{ModelID: "budget", CostPer1MPromptTokens: 1000, CostPer1MCompletionTokens: 1000, ValidationPrecision: 0.96, ValidationRecall: 0.87},
			{ModelID: "weak", CostPer1MPromptTokens: 500, CostPer1MCompletionTokens: 500, ValidationPrecision: 0.90, ValidationRecall: 0.90},
		}
		got, err := eval.SelectModel(candidates, thresholds)
		if err != nil {
			t.Fatal(err)
		}
		if got.ModelID != "budget" {
			t.Fatalf("model = %+v", got)
		}
	})

	t.Run("routing_rejects_when_no_model_meets_thresholds", func(t *testing.T) {
		_, err := eval.SelectModel([]eval.ModelProfile{
			{ModelID: "weak", CostPer1MPromptTokens: 100, ValidationPrecision: 0.5, ValidationRecall: 0.5},
		}, thresholds)
		if !errors.Is(err, eval.ErrNoModelMeetsThresholds) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("precision_drops_on_unsupported_assertions", func(t *testing.T) {
		run := eval.EvaluationRun{
			RunID:          "run-bad",
			DatasetVersion: 1,
			Split:          "validation",
			ModelID:        "model-a",
			PromptVersion:  "p1",
			SchemaVersion:  "s1",
			PromptCaseIDs:  []string{"ex-1"},
			Repetitions:    repsFor("dev-1", false),
		}
		got, err := eval.Evaluate(ctx, run, gold)
		if err != nil {
			t.Fatal(err)
		}
		if got.Precision.Value != 0.5 {
			t.Fatalf("precision = %+v", got.Precision)
		}
		if math.IsNaN(got.Precision.CI95Low) || got.Precision.CI95High > 1 {
			t.Fatalf("ci = [%v,%v]", got.Precision.CI95Low, got.Precision.CI95High)
		}
	})
}
