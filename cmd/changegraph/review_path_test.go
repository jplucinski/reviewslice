package main

import "testing"

func TestReviewDecision(t *testing.T) {
	yes := []string{"t", "tak", "y", "yes"}
	no := []string{"n", "nie", "no", ""}
	for _, answer := range yes {
		got := reviewDecision(true, sessionReadable, answer, true)
		if got != stepAnalyze {
			t.Fatalf("yes %q -> %v", answer, got)
		}
	}
	for _, answer := range no {
		got := reviewDecision(true, sessionReadable, answer, true)
		if got != stepOpen {
			t.Fatalf("no %q -> %v", answer, got)
		}
	}
	if got := reviewDecision(true, sessionReadable, "later", true); got != stepAsk {
		t.Fatalf("again %v", got)
	}
	if got := reviewDecision(true, sessionReadable, "", false); got != stepAsk {
		t.Fatalf("first ask %v", got)
	}
	if got := reviewDecision(true, sessionMissing, "n", true); got != stepAnalyze {
		t.Fatalf("missing %v", got)
	}
	if got := reviewDecision(true, sessionBroken, "t", true); got != stepBrokenSession {
		t.Fatalf("broken %v", got)
	}
	if got := reviewDecision(false, sessionReadable, "t", true); got != stepUsage {
		t.Fatalf("not a terminal %v", got)
	}
	if got := reviewDecision(false, sessionMissing, "", false); got != stepUsage {
		t.Fatalf("not a terminal, no session %v", got)
	}
}