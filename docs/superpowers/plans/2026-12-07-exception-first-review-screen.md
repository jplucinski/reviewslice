# Exception-First Review Screen Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Surface review-by-exception triage status, escalation reasons, and invariants/checks first on `ReviewScreen` while keeping `NewReview(g, blobs)` backward compatible.

**Architecture:** Add `WithTriage(report engine.TriageReport) ReviewScreen` and a top triage banner renderer (`internal/tui/triage_banner.go`). Extend `ReviewScreen` so `NodeTypeInvariant` nodes appear in `Cel` alongside change and intent, and when a triage escalation names a modified protected file, initial selection jumps directly to that file with its risks visible. Add `walk.DemoExceptionReview()` implementing Treude's refund-service example (a performance change that disabled a protected property test).

**Tech Stack:** Go 1.27, Bubble Tea v2, Lip Gloss v2, `internal/tui`, `internal/engine`, `internal/walk`, `internal/review`.

## Global Constraints

- Depends on Plan 1 (`internal/source/guard`) and Plan 2 (`internal/engine/triage.go`).
- `NewReview(g, blobs)` without `WithTriage` MUST preserve all existing `ReviewScreen` tests (starts on `Zachowanie` / `Order.java` / line with `total` for `walk.DemoReview()`).
- When `WithTriage` receives `TriageManualRequired` with an escalation path that matches a file in the graph, the screen selects that file immediately and opens its risks/questions column on wide terminals (`>= 120` columns).
- When `WithTriage` receives `TriageAutoAcceptable`, the top line clearly shows `AUTHORIZED CLASS: <name> — eligible for auto-accept` and opens on `Cel` (intent + invariants) instead of diving into implementation lines.
- `NodeTypeInvariant` nodes render inside `Cel` right after `changeTitle` and `intentTitle` so humans fight intent debt first.
- Stage only the files named in each task. Leave unrelated dirty files unstaged.

---

### Task 1: Render invariants in `Cel` and add `WithTriage` banner & initial focus to `ReviewScreen`

**Files:**
- Create: `internal/tui/triage_banner.go`
- Modify: `internal/tui/review_screen.go:30-105,320-350,760-795`
- Test: `internal/tui/triage_banner_test.go`

**Interfaces:**
- Consumes: `engine.TriageReport`, `engine.TriageAutoAcceptable`, `engine.TriageManualRequired`, `tui.ReviewScreen`, `walk.DemoReview`
- Produces:
  - `func (m ReviewScreen) WithTriage(report engine.TriageReport) ReviewScreen`
  - `func formatTriageBanner(report engine.TriageReport) string`

- [ ] **Step 1: Write the failing test**

Create `internal/tui/triage_banner_test.go`:

```go
package tui

import (
	"strings"
	"testing"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/walk"
)

func TestReviewScreenWithTriageEscalationOpensProtectedFileAndShowsBanner(t *testing.T) {
	snap := review.SnapshotRef{RepoID: "r1", BaseSHA: "a", HeadSHA: "b"}
	g := review.Graph{
		SchemaVersion: "1.0",
		Snapshot:      snap,
		Nodes: []review.Node{
			{ID: "ch", Type: review.NodeTypeChange, Title: "Optimize refunds", Summary: "Speed up refund totals"},
			{ID: "inv1", Type: review.NodeTypeInvariant, Title: "INV-4: idempotent refund", Summary: "Repeated refund request never triggers second payment"},
			{ID: "f1", Type: review.NodeTypeBehavior, Title: "src/main/java/RefundService.java", Summary: "Cache totals"},
			{ID: "f2", Type: review.NodeTypeBehavior, Title: "src/test/java/RefundPropertyTest.java", Summary: "Disabled idempotency property"},
			{ID: "r1", Type: review.NodeTypeRisk, Subtype: "test_disabled", Title: "test_disabled: src/test/java/RefundPropertyTest.java", Summary: "disabled-test markers increased from 0 to 1"},
		},
		Edges: []review.Edge{
			{ID: "e1", FromID: "r1", Relation: "escalates", ToID: "f2"},
		},
	}
	blobs := map[string]walk.Blob{
		"f1": {Before: "class RefundService {}\n", After: "class RefundService { int c; }\n"},
		"f2": {Before: "@Test void idempotent() {}\n", After: "@Disabled\n@Test void idempotent() {}\n"},
	}

	report := engine.TriageReport{
		Snapshot: snap,
		Outcome:  engine.TriageManualRequired,
		Escalations: []engine.EscalationReason{
			{Code: "test_disabled", Detail: "disabled-test markers increased from 0 to 1", Path: "src/test/java/RefundPropertyTest.java"},
		},
	}

	m := NewReview(g, blobs).WithTriage(report)
	if m.fileTitle() != "src/test/java/RefundPropertyTest.java" {
		t.Fatalf("expected escalated protected file selected, got %q", m.fileTitle())
	}
	if !m.risksOpen {
		t.Fatalf("expected risks column open for escalated file")
	}
	rendered := m.Render()
	if !strings.Contains(rendered, "EXCEPTION: manual review required") {
		t.Fatalf("missing exception banner in view:\n%s", rendered)
	}

	cel := m.CycleCategory(-1) // Zachowanie -> Cel
	rows := cel.listRows()
	foundInv := false
	for _, r := range rows {
		if strings.Contains(r, "INV-4: idempotent refund") {
			foundInv = true
		}
	}
	if !foundInv {
		t.Fatalf("expected invariant in Cel list rows, got %v", rows)
	}
}

func TestReviewScreenWithTriageAutoAcceptableStartsOnCel(t *testing.T) {
	g, blobs := walk.DemoReview()
	report := engine.TriageReport{
		Outcome:      engine.TriageAutoAcceptable,
		MatchedClass: "refund_lib_swap",
		AuthorizedBy: "owner:jane",
	}
	m := NewReview(g, blobs).WithTriage(report)
	if m.category != "Cel" {
		t.Fatalf("expected auto-acceptable review to open on Cel, got %q", m.category)
	}
	if !strings.Contains(m.Render(), "AUTHORIZED CLASS: refund_lib_swap") {
		t.Fatalf("missing authorized class banner:\n%s", m.Render())
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/tui -count=1 -run TestReviewScreenWithTriage`
Expected: FAIL to compile (`WithTriage` undefined).

- [ ] **Step 3: Write minimal implementation**

Create `internal/tui/triage_banner.go`:

```go
package tui

import (
	"fmt"
	"strings"

	"github.com/jedrz/changegraph/internal/engine"
)

func formatTriageBanner(report engine.TriageReport) string {
	switch report.Outcome {
	case engine.TriageAutoAcceptable:
		return fmt.Sprintf("AUTHORIZED CLASS: %s (by %s) — eligible for auto-accept", report.MatchedClass, report.AuthorizedBy)
	case engine.TriageManualRequired:
		if len(report.Escalations) == 0 {
			return "EXCEPTION: manual review required"
		}
		first := report.Escalations[0]
		extra := ""
		if len(report.Escalations) > 1 {
			extra = fmt.Sprintf(" (+%d more)", len(report.Escalations)-1)
		}
		if first.Path != "" {
			return fmt.Sprintf("EXCEPTION: manual review required — %s (%s)%s", first.Code, first.Path, extra)
		}
		return fmt.Sprintf("EXCEPTION: manual review required — %s%s", first.Code, extra)
	default:
		return ""
	}
}

func (m ReviewScreen) WithTriage(report engine.TriageReport) ReviewScreen {
	r := report
	m.triage = &r

	if report.Outcome == engine.TriageAutoAcceptable {
		m.category = "Cel"
		m.row = 0
		m.risksOpen = false
		return m
	}

	for _, esc := range report.Escalations {
		if strings.TrimSpace(esc.Path) == "" {
			continue
		}
		for i, f := range m.files {
			if f.title == esc.Path {
				m.category = "Zachowanie"
				m.row = i
				m.fileID = f.id
				m.scroll[m.fileID] = walk.FirstChange(m.aligned())
				if m.width >= 120 {
					m.risksOpen = true
				}
				return m
			}
		}
	}
	return m
}
```

Update `internal/tui/review_screen.go`:
1. Import `"github.com/jedrz/changegraph/internal/engine"`.
2. Add `invariants []reviewNote` and `triage *engine.TriageReport` fields to `ReviewScreen`.
3. In `NewReview`, handle `case review.NodeTypeInvariant:` inside the node switch:
```go
		case review.NodeTypeInvariant:
			m.invariants = append(m.invariants, reviewNote{
				id: string(n.ID), title: n.Title, summary: n.Summary, fileID: noteFile(g, n.ID),
			})
```
4. In `listRows()` under `case "Cel":`, include `m.invariants`:
```go
	case "Cel":
		rows := []string{m.changeTitle}
		if m.intentTitle != "" {
			rows = append(rows, m.intentTitle)
		}
		for _, inv := range m.invariants {
			rows = append(rows, inv.title)
		}
		return rows
```
5. In `sentence()` under `case "Cel":`, map row indices past `changeTitle` / `intentTitle` to the matching `m.invariants` summary.
6. In `Render()`, when `m.triage != nil`, prepend `formatTriageBanner(*m.triage)` as the top line above the sentence bar (reducing code-body height by 1 line so the frame height stays exact).

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/tui -count=1`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/tui/triage_banner.go internal/tui/triage_banner_test.go internal/tui/review_screen.go
git commit -m "Show review-by-exception triage banner, invariants, and escalated protected file first."
```

---

### Task 2: Add `walk.DemoExceptionReview()` refund-service fixture

**Files:**
- Create: `internal/walk/demo_exception.go`
- Test: `internal/walk/demo_exception_test.go`

**Interfaces:**
- Consumes: `definition.CompilePolicy`, `guard.Inspect`, `walk.ApplyGuardFindings`, `engine.TriageChange`, `walk.Blob`
- Produces:
  - `func DemoExceptionReview() (review.Graph, map[string]Blob, engine.TriageReport)`

- [ ] **Step 1: Write the failing test**

Create `internal/walk/demo_exception_test.go`:

```go
package walk_test

import (
	"testing"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/walk"
)

func TestDemoExceptionReviewEscalatesDisabledPropertyTest(t *testing.T) {
	g, blobs, triage := walk.DemoExceptionReview()
	if triage.Outcome != engine.TriageManualRequired {
		t.Fatalf("expected manual_review_required, got %+v", triage)
	}
	if len(blobs) != 2 {
		t.Fatalf("expected 2 demo blobs, got %d", len(blobs))
	}
	hasInvariant := false
	hasGuardRisk := false
	for _, n := range g.Nodes {
		if n.Type == review.NodeTypeInvariant {
			hasInvariant = true
		}
		if n.Type == review.NodeTypeRisk && n.Subtype == "test_disabled" {
			hasGuardRisk = true
		}
	}
	if !hasInvariant || !hasGuardRisk {
		t.Fatalf("expected invariant (%v) and test_disabled risk (%v)", hasInvariant, hasGuardRisk)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/walk -count=1 -run TestDemoExceptionReview`
Expected: FAIL to compile (`undefined: walk.DemoExceptionReview`).

- [ ] **Step 3: Write minimal implementation**

Create `internal/walk/demo_exception.go`:

```go
package walk

import (
	"github.com/jedrz/changegraph/internal/definition"
	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source/guard"
)

// DemoExceptionReview builds a self-contained refund-service fixture illustrating
// review by exception: a performance change that also disabled a protected property test.
func DemoExceptionReview() (review.Graph, map[string]Blob, engine.TriageReport) {
	snap := review.SnapshotRef{RepoID: "demo-refund", BaseSHA: "base-refund", HeadSHA: "head-refund"}
	pol, _ := definition.CompilePolicy(`review refund-v1 {
  protected verification_test "src/test/java/**"
  class refund_perf {
    allow "src/main/java/com/acme/refund/**"
    forbid data
    reversibility irreversible
    require property_check
    authorizedBy "owner:payments-lead"
    authorizedAt "2026-12-07"
  }
}`)

	changed := []guard.ChangedFile{
		{
			Path:   "src/main/java/com/acme/refund/RefundService.java",
			Before: "class RefundService {\n  int refunded(String id) { return store.sum(id); }\n}\n",
			After:  "class RefundService {\n  int refunded(String id) { return cache.computeIfAbsent(id, store::sum); }\n}\n",
		},
		{
			Path:   "src/test/java/com/acme/refund/RefundPropertyTest.java",
			Before: "class RefundPropertyTest {\n  @Test void repeatedRefundDoesNotPayTwice() {\n    assertEquals(1, ledger.payments());\n  }\n}\n",
			After:  "class RefundPropertyTest {\n  @Disabled(\"flaky under cache\")\n  @Test void repeatedRefundDoesNotPayTwice() {\n    assertEquals(1, ledger.payments());\n  }\n}\n",
		},
	}

	findings := guard.Inspect(changed, pol)
	g := BaseGraph(snap, []Indexed{
		{Path: changed[0].Path},
		{Path: changed[1].Path},
	})
	prov := review.Provenance{
		AuthorKind:    review.AuthorTool,
		AuthorID:      "demo",
		SchemaVersion: "1.0",
		Snapshot:      snap,
		Status:        review.StatusFact,
	}
	g.Nodes = append(g.Nodes,
		review.Node{
			ID:         "inv-1",
			Type:       review.NodeTypeInvariant,
			Title:      "INV-1: Cumulative refunds never exceed original charge",
			Summary:    "Domain property approved by payments owner; enforced by property_check.",
			Provenance: prov,
		},
		review.Node{
			ID:         "inv-4",
			Type:       review.NodeTypeInvariant,
			Title:      "INV-4: Repeated refund request never triggers a second payment",
			Summary:    "Idempotency guarantee checked by RefundPropertyTest.",
			Provenance: prov,
		},
	)
	g = ApplyGuardFindings(g, findings)

	blobs := map[string]Blob{
		"f1": {Before: changed[0].Before, After: changed[0].After},
		"f2": {Before: changed[1].Before, After: changed[1].After},
	}

	triage := engine.TriageChange(engine.TriageInput{
		Snapshot:      snap,
		Policy:        pol,
		ChangedPaths:  []string{changed[0].Path, changed[1].Path},
		Graph:         g,
		GuardFindings: findings,
	})
	return g, blobs, triage
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/walk -count=1`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/walk/demo_exception.go internal/walk/demo_exception_test.go
git commit -m "Add refund-service review-by-exception demo fixture."
```
