# Authorized Classes and Review-by-Exception Triage Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Define authorized classes of change and reversibility in CGL policies and deterministically triage every change into `auto_acceptable` or `manual_review_required` strictly from the diff, graph assessments, guard findings, and evidence.

**Architecture:** Extend `internal/definition` with new `CheckType` values (`property_check`, `formal_proof`, `mutation_check`, `staged_rollout_monitor`), `Reversibility`, and `class <name> { ... }` blocks with mandatory `authorizedBy` accountability. Add `internal/engine/triage.go` implementing pure, deterministic `TriageChange(TriageInput) TriageReport` that never reads commit messages, PR descriptions, or agent self-classifications.

**Tech Stack:** Go 1.27, standard library, `internal/definition`, `internal/source/guard`, `internal/review`, `internal/engine`.

## Global Constraints

- Depends on Plan 1 (`internal/definition/protected.go` and `internal/source/guard`).
- Class membership is determined solely from changed paths, AST/graph facts, guard findings, and recorded evidence — never from prompt text, commit messages, or agent claims.
- Every `authorized_class` MUST record `authorizedBy` (accountability); classes without an authorizer are rejected at policy compilation time.
- An `irreversible` class cannot rely solely on `staged_rollout_monitor`; it must require at least one pre-merge verification check.
- Any guard finding, any `unknown` / `not_analyzed` / forbidden dimension impact, any irreversible path outside an irreversible-ready class, or any missing/failed required check forces `manual_review_required`.
- Stage only the files named in each task. Leave unrelated dirty files unstaged.

---

### Task 1: Add `AuthorizedClass`, `Reversibility`, and extended `CheckType` to `internal/definition`

**Files:**
- Modify: `internal/definition/types.go:1-90`
- Modify: `internal/definition/policy.go:1-205`
- Create: `internal/definition/classes.go`
- Test: `internal/definition/classes_test.go`

**Interfaces:**
- Consumes: `policyLexer`, `parseCheck`, `matchGlob`, `ErrInvalidPolicy` in `internal/definition`
- Produces:
  - `CheckType` constants: `CheckPropertyCheck`, `CheckFormalProof`, `CheckMutationCheck`, `CheckStagedRollout`
  - `type Reversibility string` with `Reversible`, `Irreversible`
  - `type AuthorizedClass struct { Name string; AllowedPaths []string; ForbiddenDimensions []string; Reversibility Reversibility; RequiredChecks []CheckType; AuthorizedBy string; AuthorizedAt string }`
  - `ReviewDefinition.Classes []AuthorizedClass`, `ReviewPolicy.Classes []AuthorizedClass`
  - `ErrClassAuthorizerRequired`, `ErrIrreversibleRolloutCheck`
  - `func (c AuthorizedClass) MatchesPaths(paths []string) bool`

- [ ] **Step 1: Write the failing test**

Create `internal/definition/classes_test.go`:

```go
package definition_test

import (
	"errors"
	"testing"

	"github.com/jedrz/changegraph/internal/definition"
)

func TestCompilePolicyAuthorizedClasses(t *testing.T) {
	src := `review v3 {
  class library_swap {
    allow "pom.xml"
    allow "src/main/java/com/acme/refund/**"
    forbid architecture
    forbid data
    reversibility irreversible
    require property_check
    require test_run
    authorizedBy "owner:jane"
    authorizedAt "2026-12-07"
  }
}`
	pol, err := definition.CompilePolicy(src)
	if err != nil {
		t.Fatalf("CompilePolicy: %v", err)
	}
	if len(pol.Classes) != 1 {
		t.Fatalf("expected 1 class, got %d", len(pol.Classes))
	}
	cls := pol.Classes[0]
	if cls.Name != "library_swap" || cls.Reversibility != definition.Irreversible || cls.AuthorizedBy != "owner:jane" {
		t.Fatalf("unexpected class: %+v", cls)
	}
	if !cls.MatchesPaths([]string{"src/main/java/com/acme/refund/Totals.java"}) {
		t.Fatalf("expected path to match class")
	}
	if cls.MatchesPaths([]string{"src/main/java/com/acme/auth/Auth.java"}) {
		t.Fatalf("unexpected match outside allowed paths")
	}
}

func TestCompilePolicyRejectsClassWithoutAuthorizer(t *testing.T) {
	src := `review v3 {
  class deps {
    allow "pom.xml"
    reversibility reversible
    require test_run
  }
}`
	_, err := definition.CompilePolicy(src)
	if !errors.Is(err, definition.ErrClassAuthorizerRequired) {
		t.Fatalf("expected ErrClassAuthorizerRequired, got %v", err)
	}
}

func TestCompilePolicyRejectsIrreversibleClassWithOnlyRolloutMonitor(t *testing.T) {
	src := `review v3 {
  class payments {
    allow "src/main/java/com/acme/pay/**"
    reversibility irreversible
    require staged_rollout_monitor
    authorizedBy "owner:jane"
  }
}`
	_, err := definition.CompilePolicy(src)
	if !errors.Is(err, definition.ErrIrreversibleRolloutCheck) {
		t.Fatalf("expected ErrIrreversibleRolloutCheck, got %v", err)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/definition -count=1 -run TestCompilePolicy`
Expected: FAIL to compile (`Irreversible`, `Classes`, `ErrClassAuthorizerRequired` undefined).

- [ ] **Step 3: Write minimal implementation**

Update `internal/definition/types.go`:
- Add to `CheckType` constants:
```go
	CheckPropertyCheck CheckType = "property_check"
	CheckFormalProof   CheckType = "formal_proof"
	CheckMutationCheck CheckType = "mutation_check"
	CheckStagedRollout CheckType = "staged_rollout_monitor"
```
- Add types:
```go
// Reversibility classifies whether a change's production effects can be rolled back automatically.
type Reversibility string

const (
	Reversible   Reversibility = "reversible"
	Irreversible Reversibility = "irreversible"
)

// AuthorizedClass defines one class of change eligible for automated acceptance under review by exception.
type AuthorizedClass struct {
	Name                string
	AllowedPaths        []string
	ForbiddenDimensions []string
	Reversibility       Reversibility
	RequiredChecks      []CheckType
	AuthorizedBy        string
	AuthorizedAt        string
}
```
- Add `Classes []AuthorizedClass` to `ReviewDefinition` and `ReviewPolicy`.

Create `internal/definition/classes.go`:

```go
package definition

import (
	"path"
	"strings"
)

var (
	ErrClassAuthorizerRequired  = &PolicyError{Code: "class_authorizer_required"}
	ErrIrreversibleRolloutCheck = &PolicyError{Code: "irreversible_cannot_rely_on_rollout"}
)

func parseClass(lx *policyLexer) (AuthorizedClass, error) {
	if lx.next() != "class" {
		return AuthorizedClass{}, ErrInvalidPolicy
	}
	name := lx.next()
	if !validPolicyIdent(name) || lx.kind() != pkLBrace {
		return AuthorizedClass{}, ErrInvalidPolicy
	}
	lx.next()

	cls := AuthorizedClass{Name: name, Reversibility: Reversible}
	for lx.kind() != pkRBrace {
		if lx.kind() == pkEOF {
			return AuthorizedClass{}, ErrInvalidPolicy
		}
		switch lx.peek() {
		case "allow":
			lx.next()
			if lx.kind() != pkString {
				return AuthorizedClass{}, ErrInvalidPolicy
			}
			pat := strings.TrimSpace(lx.next())
			if pat == "" {
				return AuthorizedClass{}, ErrInvalidPolicy
			}
			cls.AllowedPaths = append(cls.AllowedPaths, path.Clean(pat))
		case "forbid":
			lx.next()
			dim := lx.next()
			if !validPolicyIdent(dim) {
				return AuthorizedClass{}, ErrInvalidPolicy
			}
			cls.ForbiddenDimensions = append(cls.ForbiddenDimensions, dim)
		case "reversibility":
			lx.next()
			rev := Reversibility(lx.next())
			if rev != Reversible && rev != Irreversible {
				return AuthorizedClass{}, ErrInvalidPolicy
			}
			cls.Reversibility = rev
		case "require":
			chk, err := parseRequire(lx)
			if err != nil {
				return AuthorizedClass{}, err
			}
			cls.RequiredChecks = append(cls.RequiredChecks, chk)
		case "authorizedBy":
			lx.next()
			if lx.kind() != pkString {
				return AuthorizedClass{}, ErrInvalidPolicy
			}
			cls.AuthorizedBy = strings.TrimSpace(lx.next())
		case "authorizedAt":
			lx.next()
			if lx.kind() != pkString {
				return AuthorizedClass{}, ErrInvalidPolicy
			}
			cls.AuthorizedAt = strings.TrimSpace(lx.next())
		default:
			return AuthorizedClass{}, ErrInvalidPolicy
		}
	}
	lx.next()
	return cls, nil
}

func validateClasses(classes []AuthorizedClass) error {
	for _, cls := range classes {
		if len(cls.AllowedPaths) == 0 || len(cls.RequiredChecks) == 0 {
			return ErrInvalidPolicy
		}
		if strings.TrimSpace(cls.AuthorizedBy) == "" {
			return ErrClassAuthorizerRequired
		}
		if cls.Reversibility == Irreversible {
			hasPreMerge := false
			for _, chk := range cls.RequiredChecks {
				if chk != CheckStagedRollout {
					hasPreMerge = true
					break
				}
			}
			if !hasPreMerge {
				return ErrIrreversibleRolloutCheck
			}
		}
	}
	return nil
}

// MatchesPaths returns true only when every changed path matches at least one AllowedPaths pattern.
func (c AuthorizedClass) MatchesPaths(paths []string) bool {
	if len(paths) == 0 {
		return false
	}
	for _, p := range paths {
		clean := strings.TrimPrefix(path.Clean(strings.ReplaceAll(p, "\\", "/")), "./")
		matched := false
		for _, pat := range c.AllowedPaths {
			if matchGlob(pat, clean) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}
```

In `internal/definition/policy.go`:
- Update `parseCheck` to recognize `property_check`, `formal_proof`, `mutation_check`, `staged_rollout_monitor`.
- In `parsePolicy`: add `case "class":` calling `parseClass(lx)` and appending to `def.Classes`.
- In `compileDefinition`: call `if err := validateClasses(def.Classes); err != nil { return ReviewPolicy{}, err }` and set `Classes: append([]AuthorizedClass(nil), def.Classes...)` on the returned `ReviewPolicy`.

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/definition -count=1`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/definition/types.go internal/definition/policy.go internal/definition/classes.go internal/definition/classes_test.go
git commit -m "Add authorized change classes and reversibility to review policy."
```

---

### Task 2: Deterministic `TriageChange` classifier in `internal/engine`

**Files:**
- Create: `internal/engine/triage.go`
- Test: `internal/engine/triage_test.go`

**Interfaces:**
- Consumes: `definition.ReviewPolicy`, `definition.AuthorizedClass`, `definition.CheckType`, `guard.Finding`, `review.Graph`, `review.Evidence`
- Produces:
  - `type TriageOutcome string` (`TriageAutoAcceptable`, `TriageManualRequired`)
  - `type EscalationReason struct { Code string; Detail string; Path string }`
  - `type TriageInput struct { Snapshot review.SnapshotRef; Policy definition.ReviewPolicy; ChangedPaths []string; Graph review.Graph; GuardFindings []guard.Finding; Evidence []review.Evidence; IrreversiblePaths []string }`
  - `type TriageReport struct { Snapshot review.SnapshotRef; PolicyVersion string; Outcome TriageOutcome; MatchedClass string; AuthorizedBy string; Reversibility definition.Reversibility; Escalations []EscalationReason; RequiredChecks []definition.CheckType; SatisfiedChecks []definition.CheckType }`
  - `func TriageChange(in TriageInput) TriageReport`

- [ ] **Step 1: Write the failing test**

Create `internal/engine/triage_test.go`:

```go
package engine_test

import (
	"testing"

	"github.com/jedrz/changegraph/internal/definition"
	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source/guard"
)

func TestTriageChangeAutoAcceptsMatchingAuthorizedClassWithPassedEvidence(t *testing.T) {
	pol, err := definition.CompilePolicy(`review v3 {
  class refund_lib_swap {
    allow "src/main/java/com/acme/refund/**"
    forbid architecture
    reversibility irreversible
    require property_check
    require test_run
    authorizedBy "owner:jane"
  }
}`)
	if err != nil {
		t.Fatalf("CompilePolicy: %v", err)
	}
	snap := review.SnapshotRef{RepoID: "r1", BaseSHA: "a", HeadSHA: "b"}
	g := review.Graph{
		Snapshot: snap,
		Assessments: []review.Assessment{
			{Dimension: review.DimBehavior, Status: review.ImpactAffected},
			{Dimension: review.DimArchitecture, Status: review.ImpactUnaffected},
		},
	}
	ev := []review.Evidence{
		{ID: "e1", Kind: "property_check", Outcome: review.OutcomePassed, ExecutionID: "run-1"},
		{ID: "e2", Kind: "test_run", Outcome: review.OutcomePassed, ExecutionID: "run-1"},
	}

	report := engine.TriageChange(engine.TriageInput{
		Snapshot:     snap,
		Policy:       pol,
		ChangedPaths: []string{"src/main/java/com/acme/refund/Totals.java"},
		Graph:        g,
		Evidence:     ev,
	})
	if report.Outcome != engine.TriageAutoAcceptable {
		t.Fatalf("expected auto_acceptable, got %+v", report)
	}
	if report.MatchedClass != "refund_lib_swap" || report.AuthorizedBy != "owner:jane" {
		t.Fatalf("unexpected match metadata: %+v", report)
	}
}

func TestTriageChangeEscalatesOnGuardFindingOutsideClassOrMissingCheck(t *testing.T) {
	pol, err := definition.CompilePolicy(`review v3 {
  class refund_lib_swap {
    allow "src/main/java/com/acme/refund/**"
    forbid architecture
    reversibility reversible
    require property_check
    authorizedBy "owner:jane"
  }
}`)
	if err != nil {
		t.Fatalf("CompilePolicy: %v", err)
	}
	snap := review.SnapshotRef{RepoID: "r1", BaseSHA: "a", HeadSHA: "b"}

	// Case 1: guard finding forces escalation even if path matches.
	r1 := engine.TriageChange(engine.TriageInput{
		Snapshot:     snap,
		Policy:       pol,
		ChangedPaths: []string{"src/main/java/com/acme/refund/Totals.java"},
		GuardFindings: []guard.Finding{
			{Path: "src/test/java/RefundPropertyTest.java", Code: guard.ViolationTestDisabled, Detail: "disabled"},
		},
		Evidence: []review.Evidence{{ID: "e1", Kind: "property_check", Outcome: review.OutcomePassed}},
	})
	if r1.Outcome != engine.TriageManualRequired || len(r1.Escalations) == 0 {
		t.Fatalf("expected manual_review_required on guard finding, got %+v", r1)
	}

	// Case 2: outside authorized class paths.
	r2 := engine.TriageChange(engine.TriageInput{
		Snapshot:     snap,
		Policy:       pol,
		ChangedPaths: []string{"src/main/java/com/acme/auth/Gate.java"},
	})
	if r2.Outcome != engine.TriageManualRequired || r2.Escalations[0].Code != "outside_authorized_class" {
		t.Fatalf("expected outside_authorized_class, got %+v", r2)
	}

	// Case 3: irreversible path cannot match a reversible class.
	r3 := engine.TriageChange(engine.TriageInput{
		Snapshot:          snap,
		Policy:            pol,
		ChangedPaths:      []string{"src/main/java/com/acme/refund/V2__drop.sql"},
		IrreversiblePaths: []string{"src/main/java/com/acme/refund/V2__drop.sql"},
		Evidence:          []review.Evidence{{ID: "e1", Kind: "property_check", Outcome: review.OutcomePassed}},
	})
	if r3.Outcome != engine.TriageManualRequired {
		t.Fatalf("expected escalation for irreversible path in reversible class, got %+v", r3)
	}

	// Case 4: forbidden dimension affected or unknown.
	r4 := engine.TriageChange(engine.TriageInput{
		Snapshot:     snap,
		Policy:       pol,
		ChangedPaths: []string{"src/main/java/com/acme/refund/Totals.java"},
		Graph: review.Graph{
			Assessments: []review.Assessment{
				{Dimension: review.DimArchitecture, Status: review.ImpactUnknown},
			},
		},
		Evidence: []review.Evidence{{ID: "e1", Kind: "property_check", Outcome: review.OutcomePassed}},
	})
	if r4.Outcome != engine.TriageManualRequired {
		t.Fatalf("expected escalation when forbidden dimension is unknown, got %+v", r4)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/engine -count=1 -run TestTriageChange`
Expected: FAIL to compile (`undefined: engine.TriageChange`).

- [ ] **Step 3: Write minimal implementation**

Create `internal/engine/triage.go`:

```go
package engine

import (
	"fmt"
	"sort"

	"github.com/jedrz/changegraph/internal/definition"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source/guard"
)

// TriageOutcome is the review-by-exception classification for one snapshot.
type TriageOutcome string

const (
	TriageAutoAcceptable TriageOutcome = "auto_acceptable"
	TriageManualRequired TriageOutcome = "manual_review_required"
)

// EscalationReason explains one deterministic reason manual review is required.
type EscalationReason struct {
	Code   string `json:"code"`
	Detail string `json:"detail"`
	Path   string `json:"path,omitempty"`
}

// TriageInput holds deterministic inputs for review-by-exception classification.
type TriageInput struct {
	Snapshot          review.SnapshotRef
	Policy            definition.ReviewPolicy
	ChangedPaths      []string
	Graph             review.Graph
	GuardFindings     []guard.Finding
	Evidence          []review.Evidence
	IrreversiblePaths []string
}

// TriageReport is the deterministic output of TriageChange.
type TriageReport struct {
	Snapshot        review.SnapshotRef       `json:"snapshot"`
	PolicyVersion   string                   `json:"policyVersion"`
	Outcome         TriageOutcome            `json:"outcome"`
	MatchedClass    string                   `json:"matchedClass,omitempty"`
	AuthorizedBy    string                   `json:"authorizedBy,omitempty"`
	Reversibility   definition.Reversibility `json:"reversibility,omitempty"`
	Escalations     []EscalationReason       `json:"escalations"`
	RequiredChecks  []definition.CheckType   `json:"requiredChecks,omitempty"`
	SatisfiedChecks []definition.CheckType   `json:"satisfiedChecks,omitempty"`
}

// TriageChange classifies a change purely from diff paths, guard findings, assessments, and evidence.
func TriageChange(in TriageInput) TriageReport {
	report := TriageReport{
		Snapshot:      in.Snapshot,
		PolicyVersion: in.Policy.PolicyVersion,
		Outcome:       TriageManualRequired,
		Escalations:   []EscalationReason{},
	}

	for _, f := range in.GuardFindings {
		report.Escalations = append(report.Escalations, EscalationReason{
			Code:   string(f.Code),
			Detail: f.Detail,
			Path:   f.Path,
		})
	}

	matched, ok := matchAuthorizedClass(in.Policy.Classes, in.ChangedPaths)
	if !ok {
		report.Escalations = append(report.Escalations, EscalationReason{
			Code:   "outside_authorized_class",
			Detail: "changed paths do not fit any authorized class in policy",
		})
		return report
	}

	report.MatchedClass = matched.Name
	report.AuthorizedBy = matched.AuthorizedBy
	report.Reversibility = matched.Reversibility
	report.RequiredChecks = append([]definition.CheckType(nil), matched.RequiredChecks...)

	if len(in.IrreversiblePaths) > 0 && matched.Reversibility != definition.Irreversible {
		for _, p := range in.IrreversiblePaths {
			report.Escalations = append(report.Escalations, EscalationReason{
				Code:   "irreversible_change_in_reversible_class",
				Detail: "irreversible path requires an irreversible-authorized class or manual review",
				Path:   p,
			})
		}
	}

	for _, dim := range matched.ForbiddenDimensions {
		if status, blocked := forbiddenDimensionBlocked(in.Graph.Assessments, dim); blocked {
			report.Escalations = append(report.Escalations, EscalationReason{
				Code:   "forbidden_dimension_impact",
				Detail: fmt.Sprintf("dimension %s has status %s", dim, status),
			})
		}
	}

	passedKinds := passedCheckKinds(in.Evidence)
	for _, chk := range matched.RequiredChecks {
		if chk == definition.CheckHumanReview {
			report.Escalations = append(report.Escalations, EscalationReason{
				Code:   "human_review_required_by_class",
				Detail: fmt.Sprintf("class %s explicitly requires human_review", matched.Name),
			})
			continue
		}
		if passedKinds[string(chk)] {
			report.SatisfiedChecks = append(report.SatisfiedChecks, chk)
		} else {
			report.Escalations = append(report.Escalations, EscalationReason{
				Code:   "missing_required_check",
				Detail: fmt.Sprintf("required check %s has no PASSED evidence", chk),
			})
		}
	}

	if len(report.Escalations) == 0 {
		report.Outcome = TriageAutoAcceptable
	}
	return report
}

func matchAuthorizedClass(classes []definition.AuthorizedClass, paths []string) (definition.AuthorizedClass, bool) {
	sorted := append([]string(nil), paths...)
	sort.Strings(sorted)
	for _, cls := range classes {
		if cls.MatchesPaths(sorted) {
			return cls, true
		}
	}
	return definition.AuthorizedClass{}, false
}

func forbiddenDimensionBlocked(assessments []review.Assessment, dim string) (review.ImpactStatus, bool) {
	for _, a := range assessments {
		if string(a.Dimension) == dim {
			if a.Status != review.ImpactUnaffected {
				return a.Status, true
			}
			return a.Status, false
		}
	}
	return "", false
}

func passedCheckKinds(evidence []review.Evidence) map[string]bool {
	out := make(map[string]bool, len(evidence))
	for _, ev := range evidence {
		if ev.Outcome == review.OutcomePassed {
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
git add internal/engine/triage.go internal/engine/triage_test.go
git commit -m "Add deterministic review-by-exception triage classifier."
```
