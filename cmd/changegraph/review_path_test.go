package main

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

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

func TestPromptReview(t *testing.T) {
	var errOut bytes.Buffer
	step, err := promptReview(true, sessionReadable, strings.NewReader("foo\nTak\n"), &errOut)
	if err != nil {
		t.Fatal(err)
	}
	if step != stepAnalyze {
		t.Fatalf("step %v", step)
	}
	if errOut.String() != "Nowa analiza? [t/n] Nowa analiza? [t/n] " {
		t.Fatalf("prompts %q", errOut.String())
	}

	errOut.Reset()
	step, err = promptReview(true, sessionReadable, strings.NewReader("\n"), &errOut)
	if err != nil || step != stepOpen {
		t.Fatalf("empty %v %v", step, err)
	}

	errOut.Reset()
	step, err = promptReview(true, sessionMissing, strings.NewReader(""), &errOut)
	if err != nil || step != stepAnalyze || errOut.Len() != 0 {
		t.Fatalf("missing %v %v %q", step, err, errOut.String())
	}

	errOut.Reset()
	step, err = promptReview(false, sessionReadable, strings.NewReader("t\n"), &errOut)
	if err != nil || step != stepUsage || errOut.Len() != 0 {
		t.Fatalf("usage %v %v %q", step, err, errOut.String())
	}

	errOut.Reset()
	_, err = promptReview(true, sessionReadable, strings.NewReader("later"), &errOut)
	if !errors.Is(err, io.EOF) {
		t.Fatalf("closed stdin %v", err)
	}
	if errOut.String() != "Nowa analiza? [t/n] " {
		t.Fatalf("one prompt %q", errOut.String())
	}
}