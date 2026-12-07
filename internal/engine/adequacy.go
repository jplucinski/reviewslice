package engine

import "github.com/jedrz/changegraph/internal/review"

// AdequacyPolicy defines empirical quality thresholds for verification suites.
type AdequacyPolicy struct {
	MinMutationScore   float64
	MaxAIFalsePositive float64
}

// CheckEvidenceSufficientForAutoAccept returns true only if ev passed and satisfies
// recorded independence flags and adequacy thresholds.
func CheckEvidenceSufficientForAutoAccept(ev review.Evidence, pol AdequacyPolicy) (bool, string) {
	if ev.Outcome != review.OutcomePassed {
		return false, "outcome_not_passed"
	}
	if ev.Independence != nil {
		if !ev.Independence.AuthorityOK {
			return false, "authority_not_independent"
		}
		if !ev.Independence.ExecutionOK {
			return false, "execution_not_independent"
		}
		if ev.Independence.CorrelatedReasoning || !ev.Independence.ReasoningOK {
			return false, "correlated_reasoning"
		}
	}
	if ev.Adequacy != nil {
		if pol.MinMutationScore > 0 && ev.Adequacy.MutationScore != nil && *ev.Adequacy.MutationScore < pol.MinMutationScore {
			return false, "mutation_score_below_threshold"
		}
		if ev.Adequacy.FaultInjectionPass != nil && !*ev.Adequacy.FaultInjectionPass {
			return false, "fault_injection_failed"
		}
		if ev.Nondeterministic && pol.MaxAIFalsePositive > 0 && ev.Adequacy.FalsePositiveRate != nil && *ev.Adequacy.FalsePositiveRate > pol.MaxAIFalsePositive {
			return false, "ai_false_positive_rate_too_high"
		}
	}
	return true, ""
}
