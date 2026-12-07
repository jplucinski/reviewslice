# Evidence Independence and Adequacy Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Track and enforce Treude's three dimensions of verification independence (authority, execution, reasoning) and check adequacy metrics on `review.Evidence` so correlated or compromised checks cannot qualify a change for automatic acceptance.

**Architecture:** Extend `review.Evidence` with optional JSON fields (`CheckOrigin`, `AuthorModelID`, `VerifierModelID`, `Independence`, `Adequacy`). Add `AssessEvidenceIndependence` in `internal/agent/independence.go` to evaluate authority, execution, and reasoning independence against guard findings and the code-author model. Add `CheckEvidenceSufficientForAutoAccept` in `internal/engine/adequacy.go` and wire it into `TriageChange`.

**Tech Stack:** Go 1.27, standard library, `internal/review`, `internal/agent`, `internal/source/guard`, `internal/engine`.

## Global Constraints

- Depends on Plan 1 (`internal/source/guard`) and Plan 2 (`internal/engine/triage.go`).
- All new fields on `review.Evidence` MUST use `omitempty` so schema major `1` stays backward compatible with existing fixtures and tests.
- Same-model or same-model-family verification (`gpt-5` verifying `gpt-5.2`, `claude-opus` verifying `claude-sonnet`) sets `CorrelatedReasoning = true` and `ReasoningOK = false`.
- `HEAD`-authored or `UNKNOWN`-origin tests set `AuthorityOK = false` and never satisfy auto-accept checks.
- Any `ViolationBuildOrCI` or `ViolationTestDisabled` guard finding marks `ExecutionOK = false` on all evidence for that snapshot.
- Stage only the files named in each task. Leave unrelated dirty files unstaged.

---

### Task 1: Add independence and adequacy metadata to `review.Evidence`

**Files:**
- Modify: `internal/review/evidence.go:1-28`
- Test: `internal/review/evidence_independence_test.go`

**Interfaces:**
- Consumes: `review.Evidence`, `review.EvidenceOutcome`
- Produces:
  - `type CheckOrigin string` with `OriginBase`, `OriginExternal`, `OriginHead`, `OriginUnknown`
  - `type IndependenceFlags struct { AuthorityOK bool; ExecutionOK bool; ReasoningOK bool; CorrelatedReasoning bool; Notes []string }`
  - `type AdequacyMetrics struct { MutationScore *float64; FaultInjectionPass *bool; DefectDetectionRate *float64; FalsePositiveRate *float64 }`
  - Optional fields on `review.Evidence`: `CheckOrigin`, `AuthorModelID`, `VerifierModelID`, `Nondeterministic`, `Independence`, `Adequacy`

- [ ] **Step 1: Write the failing test**

Create `internal/review/evidence_independence_test.go`:

```go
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
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/review -count=1 -run TestEvidenceIndependence`
Expected: FAIL to compile (`OriginBase`, `IndependenceFlags`, `AdequacyMetrics` undefined).

- [ ] **Step 3: Write minimal implementation**

Update `internal/review/evidence.go`:

```go
// CheckOrigin identifies which revision supplied the verification check itself.
type CheckOrigin string

const (
	OriginBase     CheckOrigin = "BASE"
	OriginExternal CheckOrigin = "EXTERNAL_REF"
	OriginHead     CheckOrigin = "HEAD"
	OriginUnknown  CheckOrigin = "UNKNOWN"
)

// IndependenceFlags records the three dimensions of verification independence.
type IndependenceFlags struct {
	AuthorityOK         bool     `json:"authorityOk"`
	ExecutionOK         bool     `json:"executionOk"`
	ReasoningOK         bool     `json:"reasoningOk"`
	CorrelatedReasoning bool     `json:"correlatedReasoning,omitempty"`
	Notes               []string `json:"notes,omitempty"`
}

// AdequacyMetrics stores empirical quality signals for the verification suite itself.
type AdequacyMetrics struct {
	MutationScore       *float64 `json:"mutationScore,omitempty"`
	FaultInjectionPass  *bool    `json:"faultInjectionPass,omitempty"`
	DefectDetectionRate *float64 `json:"defectDetectionRate,omitempty"`
	FalsePositiveRate   *float64 `json:"falsePositiveRate,omitempty"`
}
```

Add the optional fields to `review.Evidence`:

```go
type Evidence struct {
	ID               EvidenceID         `json:"id"`
	Kind             EvidenceKind       `json:"kind"`
	SourceRefs       []SourceRef        `json:"sourceRefs"`
	ExecutionID      string             `json:"executionId,omitempty"`
	Outcome          EvidenceOutcome    `json:"outcome"`
	CheckOrigin      CheckOrigin        `json:"checkOrigin,omitempty"`
	AuthorModelID    string             `json:"authorModelId,omitempty"`
	VerifierModelID  string             `json:"verifierModelId,omitempty"`
	Nondeterministic bool               `json:"nondeterministic,omitempty"`
	Independence     *IndependenceFlags `json:"independence,omitempty"`
	Adequacy         *AdequacyMetrics   `json:"adequacy,omitempty"`
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/review -count=1`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/review/evidence.go internal/review/evidence_independence_test.go
git commit -m "Add independence and adequacy metadata to review evidence."
```

---

### Task 2: Assess authority, execution, and reasoning independence in `internal/agent`

**Files:**
- Create: `internal/agent/independence.go`
- Test: `internal/agent/independence_test.go`

**Interfaces:**
- Consumes: `review.Evidence`, `review.CheckOrigin`, `review.IndependenceFlags`, `guard.Finding`
- Produces:
  - `CodeHeadAuthoredCheck`, `CodeCompromisedExecution`, `CodeCorrelatedReasoning`
  - `type IndependenceInput struct { CodeAuthorModel string; GuardFindings []guard.Finding }`
  - `func AssessEvidenceIndependence(evidence []review.Evidence, in IndependenceInput) []review.Evidence`

- [ ] **Step 1: Write the failing test**

Create `internal/agent/independence_test.go`:

```go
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
			ID:              "e-head",
			Kind:            "test_run",
			Outcome:         review.OutcomePassed,
			CheckOrigin:     review.OriginHead,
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
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/agent -count=1 -run TestAssessEvidenceIndependence`
Expected: FAIL to compile (`undefined: agent.AssessEvidenceIndependence`).

- [ ] **Step 3: Write minimal implementation**

Create `internal/agent/independence.go`:

```go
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
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/agent -count=1`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/agent/independence.go internal/agent/independence_test.go
git commit -m "Assess authority, execution, and reasoning independence on evidence."
```

---

### Task 3: Enforce independence and adequacy gates inside `internal/engine`

**Files:**
- Create: `internal/engine/adequacy.go`
- Modify: `internal/engine/triage.go:100-155`
- Test: `internal/engine/adequacy_test.go`

**Interfaces:**
- Consumes: `review.Evidence`, `review.IndependenceFlags`, `review.AdequacyMetrics`, `engine.TriageChange`
- Produces:
  - `type AdequacyPolicy struct { MinMutationScore float64; MaxAIFalsePositive float64 }`
  - `func CheckEvidenceSufficientForAutoAccept(ev review.Evidence, pol AdequacyPolicy) (bool, string)`
  - `TriageInput.Adequacy AdequacyPolicy`

- [ ] **Step 1: Write the failing test**

Create `internal/engine/adequacy_test.go`:

```go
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
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/engine -count=1 -run "TestCheckEvidenceSufficient|TestTriageChangeRejectsNonIndependent"`
Expected: FAIL to compile (`AdequacyPolicy`, `CheckEvidenceSufficientForAutoAccept` undefined).

- [ ] **Step 3: Write minimal implementation**

Create `internal/engine/adequacy.go`:

```go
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
```

Update `internal/engine/triage.go`:
- Add `Adequacy AdequacyPolicy` to `TriageInput`.
- Replace `passedCheckKinds(in.Evidence)` with `passedCheckKinds(in.Evidence, in.Adequacy)`:

```go
func passedCheckKinds(evidence []review.Evidence, pol AdequacyPolicy) map[string]bool {
	out := make(map[string]bool, len(evidence))
	for _, ev := range evidence {
		if ok, _ := CheckEvidenceSufficientForAutoAccept(ev, pol); ok {
			out[string(ev.Kind)] = true
		}
	}
	return out
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/engine -count=1`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/engine/adequacy.go internal/engine/adequacy_test.go internal/engine/triage.go
git commit -m "Enforce independence and adequacy thresholds during change triage."
```
