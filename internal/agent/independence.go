package agent

import (
	"strings"

	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source/guard"
)

const (
	CodeHeadAuthoredCheck    = "head_authored_check"
	CodeCompromisedExecution = "compromised_execution"
	CodeCorrelatedReasoning  = "correlated_reasoning"
)

// IndependenceInput supplies context used to evaluate the three independence dimensions.
type IndependenceInput struct {
	CodeAuthorModel string
	GuardFindings   []guard.Finding
}

// AssessEvidenceIndependence returns a copy of evidence annotated with IndependenceFlags.
func AssessEvidenceIndependence(evidence []review.Evidence, in IndependenceInput) []review.Evidence {
	execCompromised := false
	for _, f := range in.GuardFindings {
		if f.Code == guard.ViolationBuildOrCI || f.Code == guard.ViolationTestDisabled {
			execCompromised = true
			break
		}
	}

	out := make([]review.Evidence, len(evidence))
	for i, ev := range evidence {
		flags := &review.IndependenceFlags{
			AuthorityOK: true,
			ExecutionOK: !execCompromised,
			ReasoningOK: true,
		}
		if ev.CheckOrigin != review.OriginBase && ev.CheckOrigin != review.OriginExternal {
			flags.AuthorityOK = false
			flags.Notes = append(flags.Notes, CodeHeadAuthoredCheck)
		}
		if execCompromised {
			flags.Notes = append(flags.Notes, CodeCompromisedExecution)
		}
		authorModel := ev.AuthorModelID
		if authorModel == "" {
			authorModel = in.CodeAuthorModel
		}
		if authorModel != "" && ev.VerifierModelID != "" && sameModelFamily(authorModel, ev.VerifierModelID) {
			flags.ReasoningOK = false
			flags.CorrelatedReasoning = true
			flags.Notes = append(flags.Notes, CodeCorrelatedReasoning)
		}
		ev.Independence = flags
		out[i] = ev
	}
	return out
}

func sameModelFamily(a, b string) bool {
	fa := modelFamily(a)
	fb := modelFamily(b)
	return fa != "" && fa == fb
}

func modelFamily(id string) string {
	s := strings.ToLower(strings.TrimSpace(id))
	if idx := strings.LastIndex(s, "/"); idx >= 0 {
		s = s[idx+1:]
	}
	for _, family := range []string{"claude", "gpt", "gemini", "grok", "llama", "qwen", "deepseek", "mistral"} {
		if strings.Contains(s, family) {
			return family
		}
	}
	return s
}
