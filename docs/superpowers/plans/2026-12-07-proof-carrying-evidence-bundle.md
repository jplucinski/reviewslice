# Proof-Carrying Evidence Bundle Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Attach a machine-checkable proof-carrying evidence bundle to exported JSON reports and verify it read-only inside `changegraph ci` (`ValidateSnapshot`).

**Architecture:** Add `internal/presentation/bundle.go` to construct a deterministic `ProofBundle` from `review.Graph`, `engine.TriageReport`, `[]review.Evidence`, and `[]engine.DecisionRecord`. Embed `ProofBundle` optionally in `ReportOptions` and `reportDoc` JSON output (`"proofBundle"`). Extend `internal/cli/ci.go` (`ValidateSnapshot`) to reject auto-accepted bundles with missing authorizers, open escalations, snapshot mismatch, or non-independent evidence (`ExitBundleInvalid = 6`).

**Tech Stack:** Go 1.27, `encoding/json`, `internal/presentation`, `internal/cli`, `internal/engine`, `internal/review`.

## Global Constraints

- Depends on Plan 2 (`engine.TriageReport`) and Plan 3 (`review.IndependenceFlags`).
- Export remains 100% deterministic for the same inputs (FR23): all slices (`Escalations`, `InvariantIDs`, `Evidence`) are sorted before encoding.
- Reports without `"proofBundle"` continue to validate under existing `ValidateSnapshot` rules (zero breaking changes).
- `ValidateSnapshot` stays strictly read-only (`ReadOnly: true`, `Posted: false`, `Approved: false`); it never posts or merges.
- Stage only the files named in each task. Leave unrelated dirty files unstaged.

---

### Task 1: Build and render deterministic `ProofBundle` in `internal/presentation`

**Files:**
- Create: `internal/presentation/bundle.go`
- Modify: `internal/presentation/report.go:38-85,545-580`
- Test: `internal/presentation/bundle_test.go`

**Interfaces:**
- Consumes: `review.Graph`, `review.Evidence`, `engine.TriageReport`, `engine.DecisionRecord`, `presentation.RenderReport`
- Produces:
  - `type AcceptanceMode string` (`ModeAutoAccepted`, `ModeHumanException`, `ModeBlocked`)
  - `type BundleEvidence struct { ID, Kind, Outcome, ExecutionID, CheckOrigin string; AuthorityOK, ExecutionOK, ReasoningOK bool }`
  - `type ProofBundle struct { HeadSHA, BaseSHA, PolicyVersion string; AcceptanceMode AcceptanceMode; MatchedClass, AuthorizedBy, Reversibility string; Escalations, InvariantIDs []string; Evidence []BundleEvidence }`
  - `func BuildProofBundle(g review.Graph, triage engine.TriageReport, evidence []review.Evidence, decisions []engine.DecisionRecord) ProofBundle`
  - `ReportOptions.ProofBundle *ProofBundle`

- [ ] **Step 1: Write the failing test**

Create `internal/presentation/bundle_test.go`:

```go
package presentation_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/jedrz/changegraph/internal/definition"
	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/presentation"
	"github.com/jedrz/changegraph/internal/review"
)

func TestBuildAndRenderProofBundleDeterministicJSON(t *testing.T) {
	snap := review.SnapshotRef{RepoID: "r1", BaseSHA: "base1", HeadSHA: "head1"}
	g := review.Graph{
		SchemaVersion: "1.0",
		GraphID:       "g1",
		Snapshot:      snap,
		Nodes: []review.Node{
			{ID: "inv-4", Type: review.NodeTypeInvariant, Title: "Idempotent"},
			{ID: "inv-1", Type: review.NodeTypeInvariant, Title: "Bounded"},
		},
	}
	triage := engine.TriageReport{
		Snapshot:      snap,
		PolicyVersion: "v3",
		Outcome:       engine.TriageAutoAcceptable,
		MatchedClass:  "refund_lib_swap",
		AuthorizedBy:  "owner:jane",
		Reversibility: definition.Irreversible,
	}
	ev := []review.Evidence{
		{
			ID:          "e2",
			Kind:        "test_run",
			Outcome:     review.OutcomePassed,
			ExecutionID: "run-9",
			CheckOrigin: review.OriginBase,
			Independence: &review.IndependenceFlags{
				AuthorityOK: true, ExecutionOK: true, ReasoningOK: true,
			},
		},
	}

	bundle := presentation.BuildProofBundle(g, triage, ev, nil)
	if bundle.AcceptanceMode != presentation.ModeAutoAccepted {
		t.Fatalf("expected auto_accepted, got %q", bundle.AcceptanceMode)
	}
	if len(bundle.InvariantIDs) != 2 || bundle.InvariantIDs[0] != "inv-1" {
		t.Fatalf("expected sorted invariant IDs, got %v", bundle.InvariantIDs)
	}

	var out1, out2 bytes.Buffer
	cov := engine.CoverageReport{Snapshot: snap, PolicyVersion: "v3"}
	opts := presentation.ReportOptions{Format: presentation.FormatJSON, OmitTimestamps: true, ProofBundle: &bundle}
	if err := presentation.RenderReport(&out1, g, cov, opts); err != nil {
		t.Fatalf("RenderReport 1: %v", err)
	}
	if err := presentation.RenderReport(&out2, g, cov, opts); err != nil {
		t.Fatalf("RenderReport 2: %v", err)
	}
	if out1.String() != out2.String() {
		t.Fatalf("expected deterministic output")
	}

	var decoded struct {
		ProofBundle *presentation.ProofBundle `json:"proofBundle"`
	}
	if err := json.Unmarshal(out1.Bytes(), &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if decoded.ProofBundle == nil || decoded.ProofBundle.MatchedClass != "refund_lib_swap" {
		t.Fatalf("unexpected decoded bundle: %+v", decoded.ProofBundle)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/presentation -count=1 -run TestBuildAndRenderProofBundle`
Expected: FAIL to compile (`BuildProofBundle`, `ProofBundle` undefined).

- [ ] **Step 3: Write minimal implementation**

Create `internal/presentation/bundle.go`:

```go
package presentation

import (
	"sort"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
)

// AcceptanceMode records how a snapshot satisfied review-by-exception criteria.
type AcceptanceMode string

const (
	ModeAutoAccepted   AcceptanceMode = "auto_accepted"
	ModeHumanException AcceptanceMode = "human_exception_review"
	ModeBlocked        AcceptanceMode = "blocked"
)

// BundleEvidence is one machine-checkable verification record inside a ProofBundle.
type BundleEvidence struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Outcome     string `json:"outcome"`
	ExecutionID string `json:"executionId,omitempty"`
	CheckOrigin string `json:"checkOrigin,omitempty"`
	AuthorityOK bool   `json:"authorityOk"`
	ExecutionOK bool   `json:"executionOk"`
	ReasoningOK bool   `json:"reasoningOk"`
}

// ProofBundle is the proof-carrying verification envelope bound to one snapshot revision.
type ProofBundle struct {
	HeadSHA        string           `json:"headSha"`
	BaseSHA        string           `json:"baseSha"`
	PolicyVersion  string           `json:"policyVersion"`
	AcceptanceMode AcceptanceMode   `json:"acceptanceMode"`
	MatchedClass   string           `json:"matchedClass,omitempty"`
	AuthorizedBy   string           `json:"authorizedBy,omitempty"`
	Reversibility  string           `json:"reversibility,omitempty"`
	Escalations    []string         `json:"escalations"`
	InvariantIDs   []string         `json:"invariantIds"`
	Evidence       []BundleEvidence `json:"evidence"`
}

// BuildProofBundle assembles a sorted, deterministic proof bundle for export and CI verification.
func BuildProofBundle(g review.Graph, triage engine.TriageReport, evidence []review.Evidence, decisions []engine.DecisionRecord) ProofBundle {
	b := ProofBundle{
		HeadSHA:       g.Snapshot.HeadSHA,
		BaseSHA:       g.Snapshot.BaseSHA,
		PolicyVersion: triage.PolicyVersion,
		MatchedClass:  triage.MatchedClass,
		AuthorizedBy:  triage.AuthorizedBy,
		Reversibility: string(triage.Reversibility),
		Escalations:   make([]string, 0, len(triage.Escalations)),
		InvariantIDs:  []string{},
		Evidence:      make([]BundleEvidence, 0, len(evidence)),
	}

	for _, esc := range triage.Escalations {
		line := esc.Code
		if esc.Path != "" {
			line += ":" + esc.Path
		}
		b.Escalations = append(b.Escalations, line)
	}
	sort.Strings(b.Escalations)

	for _, n := range g.Nodes {
		if n.Type == review.NodeTypeInvariant {
			b.InvariantIDs = append(b.InvariantIDs, string(n.ID))
		}
	}
	sort.Strings(b.InvariantIDs)

	for _, ev := range evidence {
		item := BundleEvidence{
			ID:          string(ev.ID),
			Kind:        string(ev.Kind),
			Outcome:     string(ev.Outcome),
			ExecutionID: ev.ExecutionID,
			CheckOrigin: string(ev.CheckOrigin),
		}
		if ev.Independence != nil {
			item.AuthorityOK = ev.Independence.AuthorityOK
			item.ExecutionOK = ev.Independence.ExecutionOK
			item.ReasoningOK = ev.Independence.ReasoningOK && !ev.Independence.CorrelatedReasoning
		}
		b.Evidence = append(b.Evidence, item)
	}
	sort.Slice(b.Evidence, func(i, j int) bool { return b.Evidence[i].ID < b.Evidence[j].ID })

	switch {
	case triage.Outcome == engine.TriageAutoAcceptable:
		b.AcceptanceMode = ModeAutoAccepted
	case hasHumanApproval(decisions, g.Snapshot.HeadSHA):
		b.AcceptanceMode = ModeHumanException
	default:
		b.AcceptanceMode = ModeBlocked
	}
	return b
}

func hasHumanApproval(decisions []engine.DecisionRecord, headSHA string) bool {
	for _, d := range decisions {
		if d.Actor.Kind == review.AuthorHuman && d.Snapshot.HeadSHA == headSHA && d.Status != "" {
			return true
		}
	}
	return false
}
```

Update `internal/presentation/report.go`:
- Add `ProofBundle *ProofBundle` to `ReportOptions`.
- Add `ProofBundle *ProofBundle `json:"proofBundle,omitempty"`` to `reportDoc`.
- Pass `opts.ProofBundle` into `renderJSON(g, cov, opts.ProofBundle)` and assign `doc.ProofBundle = bundle`.

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/presentation -count=1`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/presentation/bundle.go internal/presentation/bundle_test.go internal/presentation/report.go
git commit -m "Add deterministic proof-carrying evidence bundle to JSON report exports."
```

---

### Task 2: Verify `proofBundle` inside `cli.ValidateSnapshot`

**Files:**
- Modify: `internal/cli/ci.go:10-145,175-205`
- Test: `internal/cli/ci_bundle_test.go`

**Interfaces:**
- Consumes: `presentation.ProofBundle`, `cli.ValidateSnapshot`, `cli.SnapshotGate`
- Produces:
  - `ExitBundleInvalid = 6`
  - Proof-bundle integrity verification in `ValidateSnapshot` (`BUNDLE_INVALID`, `BUNDLE_BLOCKED`)

- [ ] **Step 1: Write the failing test**

Create `internal/cli/ci_bundle_test.go`:

```go
package cli_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/jedrz/changegraph/internal/cli"
	"github.com/jedrz/changegraph/internal/presentation"
)

func TestValidateSnapshotChecksProofBundleIntegrity(t *testing.T) {
	makeReport := func(b presentation.ProofBundle) []byte {
		raw, err := json.Marshal(map[string]any{
			"policyVersion": "v3",
			"snapshot":      map[string]any{"headSha": "head-1"},
			"gaps":          []string{},
			"proofBundle":   b,
		})
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		return raw
	}

	// Valid auto-accepted bundle passes.
	okGate, err := cli.ValidateSnapshot(context.Background(), cli.SnapshotGateInput{
		HeadSHA: "head-1",
		Report: makeReport(presentation.ProofBundle{
			HeadSHA:        "head-1",
			PolicyVersion:  "v3",
			AcceptanceMode: presentation.ModeAutoAccepted,
			MatchedClass:   "refund_lib_swap",
			AuthorizedBy:   "owner:jane",
			Evidence: []presentation.BundleEvidence{
				{ID: "e1", Kind: "property_check", Outcome: "PASSED", AuthorityOK: true, ExecutionOK: true, ReasoningOK: true},
			},
		}),
	})
	if err != nil || okGate.Exit != cli.ExitOK {
		t.Fatalf("expected OK for valid bundle, got gate=%+v err=%v", okGate, err)
	}

	// Auto-accepted bundle with non-independent evidence fails with ExitBundleInvalid.
	badGate, err := cli.ValidateSnapshot(context.Background(), cli.SnapshotGateInput{
		HeadSHA: "head-1",
		Report: makeReport(presentation.ProofBundle{
			HeadSHA:        "head-1",
			PolicyVersion:  "v3",
			AcceptanceMode: presentation.ModeAutoAccepted,
			MatchedClass:   "refund_lib_swap",
			AuthorizedBy:   "owner:jane",
			Evidence: []presentation.BundleEvidence{
				{ID: "e1", Kind: "test_run", Outcome: "PASSED", AuthorityOK: false, ExecutionOK: true, ReasoningOK: true},
			},
		}),
	})
	if err != nil || badGate.Exit != cli.ExitBundleInvalid || badGate.Code != "BUNDLE_INVALID" {
		t.Fatalf("expected ExitBundleInvalid, got gate=%+v err=%v", badGate, err)
	}

	// Blocked bundle fails with ExitBundleInvalid.
	blockedGate, err := cli.ValidateSnapshot(context.Background(), cli.SnapshotGateInput{
		HeadSHA: "head-1",
		Report: makeReport(presentation.ProofBundle{
			HeadSHA:        "head-1",
			PolicyVersion:  "v3",
			AcceptanceMode: presentation.ModeBlocked,
			Escalations:    []string{"test_disabled:RefundPropertyTest.java"},
		}),
	})
	if err != nil || blockedGate.Exit != cli.ExitBundleInvalid || blockedGate.Code != "BUNDLE_BLOCKED" {
		t.Fatalf("expected BUNDLE_BLOCKED, got gate=%+v err=%v", blockedGate, err)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/cli -count=1 -run TestValidateSnapshotChecksProofBundle`
Expected: FAIL to compile (`ExitBundleInvalid` undefined).

- [ ] **Step 3: Write minimal implementation**

Update `internal/cli/ci.go`:
1. Add `ExitBundleInvalid = 6` to constants.
2. Add `ProofBundle *presentation.ProofBundle `json:"proofBundle,omitempty"`` to `exportedReport` (importing `github.com/jedrz/changegraph/internal/presentation`).
3. In `ValidateSnapshot`, after checking `reportHead != head` and before returning `ExitOK`, add:

```go
	if doc.ProofBundle != nil {
		if code, ok := validateProofBundle(*doc.ProofBundle, head); !ok {
			result.Exit = ExitBundleInvalid
			result.Code = code
			return result, nil
		}
	}
```

Add helper `validateProofBundle`:

```go
func validateProofBundle(b presentation.ProofBundle, head string) (string, bool) {
	if strings.TrimSpace(b.HeadSHA) != head {
		return "SNAPSHOT_MISMATCH", false
	}
	switch b.AcceptanceMode {
	case presentation.ModeBlocked:
		return "BUNDLE_BLOCKED", false
	case presentation.ModeAutoAccepted:
		if strings.TrimSpace(b.MatchedClass) == "" || strings.TrimSpace(b.AuthorizedBy) == "" || len(b.Escalations) > 0 || len(b.Evidence) == 0 {
			return "BUNDLE_INVALID", false
		}
		for _, ev := range b.Evidence {
			if ev.Outcome != "PASSED" || !ev.AuthorityOK || !ev.ExecutionOK || !ev.ReasoningOK {
				return "BUNDLE_INVALID", false
			}
		}
		return "", true
	case presentation.ModeHumanException:
		return "", true
	default:
		return "BUNDLE_INVALID", false
	}
}
```

4. In `ciError`, add `case ExitBundleInvalid:` returning `&Error{Exit: ExitBundleInvalid, Code: result.Code, Description: "proof bundle did not satisfy verification requirements", SuggestedAction: "resolve escalations or re-run independent checks and re-export"}`.

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/cli -count=1`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/cli/ci.go internal/cli/ci_bundle_test.go
git commit -m "Validate proof-carrying evidence bundles in changegraph ci."
```
