package agent_test

import (
	"testing"

	"github.com/jedrz/changegraph/internal/agent"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source/guard"
)

func TestAssessEvidenceIndependenceFlagsAllThreeDimensions(t *testing.T) {
	input := []review.Evidence{
		{
			ID:          "e-head",
			Kind:        "test_run",
			Outcome:     review.OutcomePassed,
			CheckOrigin: review.OriginHead,
		},
		{
			ID:               "e-correlated",
			Kind:             "semantic_analysis",
			Outcome:          review.OutcomePassed,
			CheckOrigin:      review.OriginExternal,
			VerifierModelID:  "anthropic/claude-opus-5",
			Nondeterministic: true,
		},
		{
			ID:          "e-clean",
			Kind:        "property_check",
			Outcome:     review.OutcomePassed,
			CheckOrigin: review.OriginBase,
		},
	}

	assessed := agent.AssessEvidenceIndependence(input, agent.IndependenceInput{
		CodeAuthorModel: "anthropic/claude-sonnet-5",
		GuardFindings: []guard.Finding{
			{Path: "pom.xml", Code: guard.ViolationBuildOrCI, Detail: "pom modified"},
		},
	})

	if assessed[0].Independence.AuthorityOK {
		t.Fatalf("expected HEAD check to fail AuthorityOK")
	}
	if assessed[0].Independence.ExecutionOK {
		t.Fatalf("expected pom.xml change to fail ExecutionOK")
	}
	if !assessed[1].Independence.CorrelatedReasoning || assessed[1].Independence.ReasoningOK {
		t.Fatalf("expected same-family model to flag CorrelatedReasoning: %+v", assessed[1].Independence)
	}
	if !assessed[2].Independence.AuthorityOK || !assessed[2].Independence.ReasoningOK {
		t.Fatalf("expected BASE deterministic check to pass authority and reasoning: %+v", assessed[2].Independence)
	}
}
