package review_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/jedrz/changegraph/internal/review"
)

func TestEvidenceIndependenceJSONRoundTripAndOmitEmpty(t *testing.T) {
	minimal := review.Evidence{ID: "e1", Kind: "test_run", Outcome: review.OutcomePassed}
	raw, err := json.Marshal(minimal)
	if err != nil {
		t.Fatalf("marshal minimal: %v", err)
	}
	if strings.Contains(string(raw), "independence") || strings.Contains(string(raw), "adequacy") {
		t.Fatalf("expected optional fields omitted, got %s", raw)
	}

	mut := 0.85
	full := review.Evidence{
		ID:              "e2",
		Kind:            "property_check",
		Outcome:         review.OutcomePassed,
		CheckOrigin:     review.OriginBase,
		AuthorModelID:   "claude-sonnet-5",
		VerifierModelID: "gpt-5.6",
		Independence: &review.IndependenceFlags{
			AuthorityOK: true,
			ExecutionOK: true,
			ReasoningOK: true,
		},
		Adequacy: &review.AdequacyMetrics{MutationScore: &mut},
	}
	raw, err = json.Marshal(full)
	if err != nil {
		t.Fatalf("marshal full: %v", err)
	}
	var decoded review.Evidence
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal full: %v", err)
	}
	if decoded.CheckOrigin != review.OriginBase || decoded.Independence == nil || !decoded.Independence.AuthorityOK {
		t.Fatalf("unexpected decoded evidence: %+v", decoded)
	}
	if decoded.Adequacy == nil || decoded.Adequacy.MutationScore == nil || *decoded.Adequacy.MutationScore != 0.85 {
		t.Fatalf("unexpected adequacy: %+v", decoded.Adequacy)
	}
}
