package engine_test

import (
	"testing"

	"github.com/jedrz/changegraph/internal/definition"
	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
)

func TestCheckEvidenceSufficientForAutoAccept(t *testing.T) {
	lowMut := 0.40
	highMut := 0.85
	highFP := 0.30

	pol := engine.AdequacyPolicy{MinMutationScore: 0.70, MaxAIFalsePositive: 0.10}

	ok, reason := engine.CheckEvidenceSufficientForAutoAccept(review.Evidence{
		ID:      "e1",
		Kind:    "property_check",
		Outcome: review.OutcomePassed,
		Independence: &review.IndependenceFlags{
			AuthorityOK: false, ExecutionOK: true, ReasoningOK: true,
		},
	}, pol)
	if ok || reason != "authority_not_independent" {
		t.Fatalf("expected authority rejection, got ok=%v reason=%q", ok, reason)
	}

	ok, reason = engine.CheckEvidenceSufficientForAutoAccept(review.Evidence{
		ID:      "e2",
		Kind:    "property_check",
		Outcome: review.OutcomePassed,
		Independence: &review.IndependenceFlags{
			AuthorityOK: true, ExecutionOK: true, ReasoningOK: true,
		},
		Adequacy: &review.AdequacyMetrics{MutationScore: &lowMut},
	}, pol)
	if ok || reason != "mutation_score_below_threshold" {
		t.Fatalf("expected mutation rejection, got ok=%v reason=%q", ok, reason)
	}

	ok, reason = engine.CheckEvidenceSufficientForAutoAccept(review.Evidence{
		ID:               "e3",
		Kind:             "semantic_analysis",
		Outcome:          review.OutcomePassed,
		Nondeterministic: true,
		Independence: &review.IndependenceFlags{
			AuthorityOK: true, ExecutionOK: true, ReasoningOK: true,
		},
		Adequacy: &review.AdequacyMetrics{FalsePositiveRate: &highFP},
	}, pol)
	if ok || reason != "ai_false_positive_rate_too_high" {
		t.Fatalf("expected FP rejection, got ok=%v reason=%q", ok, reason)
	}

	ok, reason = engine.CheckEvidenceSufficientForAutoAccept(review.Evidence{
		ID:      "e4",
		Kind:    "property_check",
		Outcome: review.OutcomePassed,
		Independence: &review.IndependenceFlags{
			AuthorityOK: true, ExecutionOK: true, ReasoningOK: true,
		},
		Adequacy: &review.AdequacyMetrics{MutationScore: &highMut},
	}, pol)
	if !ok || reason != "" {
		t.Fatalf("expected acceptance, got ok=%v reason=%q", ok, reason)
	}
}

func TestTriageChangeRejectsNonIndependentPassedEvidence(t *testing.T) {
	pol, err := definition.CompilePolicy(`review v3 {
  class safe_refactor {
    allow "src/main/java/**"
    reversibility reversible
    require test_run
    authorizedBy "owner:jane"
  }
}`)
	if err != nil {
		t.Fatalf("CompilePolicy: %v", err)
	}
	report := engine.TriageChange(engine.TriageInput{
		Policy:       pol,
		ChangedPaths: []string{"src/main/java/Foo.java"},
		Evidence: []review.Evidence{
			{
				ID:      "e1",
				Kind:    "test_run",
				Outcome: review.OutcomePassed,
				Independence: &review.IndependenceFlags{
					AuthorityOK: false, ExecutionOK: true, ReasoningOK: true,
				},
			},
		},
	})
	if report.Outcome != engine.TriageManualRequired {
		t.Fatalf("expected manual_review_required when evidence fails independence, got %+v", report)
	}
}
