# Post-Merge Audit and Behavioral Digest Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Support non-blocking post-merge sampling audits of auto-accepted changes (tracking Treude's four escaped-defect root causes) and multi-commit behavioral/architectural digests for shared awareness and drift detection.

**Architecture:** Add pure audit sampling and aggregation in `internal/engine/audit.go`, SQLite persistence in `internal/adapters/sqlite/audit.go`, multi-commit behavioral & cross-boundary drift summarization in `internal/walk/digest.go`, and read/write CLI subcommands `changegraph audit` and `changegraph digest` in `internal/cli/audit.go`.

**Tech Stack:** Go 1.27, `database/sql` + `modernc.org/sqlite`, Cobra 1.10, `internal/engine`, `internal/adapters/sqlite`, `internal/walk`, `internal/cli`.

## Global Constraints

- One Go module (`github.com/jedrz/changegraph`); consumer interfaces; `context.Context` for every SQLite/I/O call; explicit `(T, error)` returns.
- Post-merge audits NEVER block merging; they record escaped defects after merge using the four causes from Treude (`inadequate_check`, `wrong_spec`, `env_assumption_violated`, `verification_infra_failure`) plus `no_defect`.
- Sampling is deterministic for a given `(candidates, rate, seed)` so audits are reproducible in CI and tests.
- SQLite table creation uses an idempotent `CREATE TABLE IF NOT EXISTS post_merge_audits` helper so existing `.changegraph` databases upgrade cleanly without data loss.
- Stage only the files named in each task. Leave unrelated dirty files unstaged.

---

### Task 1: Audit model, seeded sampling, and summary in `internal/engine`

**Files:**
- Create: `internal/engine/audit.go`
- Test: `internal/engine/audit_test.go`

**Interfaces:**
- Consumes: nothing outside standard library
- Produces:
  - `type EscapeCause string` (`CauseNone`, `CauseInadequateCheck`, `CauseWrongSpec`, `CauseEnvAssumption`, `CauseInfraFailure`)
  - `type AuditRecord struct { ID, HeadSHA, MatchedClass, AuditorID string; DefectFound bool; Cause EscapeCause; Notes string; RecordedAt time.Time }`
  - `type AuditSummary struct { TotalAudited, DefectsFound int; EscapeRate float64; ByCause map[EscapeCause]int }`
  - `func ValidateAuditRecord(r AuditRecord) error`
  - `func SelectAuditSample(candidates []string, rate float64, seed int64) []string`
  - `func SummarizeAudits(records []AuditRecord) AuditSummary`

- [ ] **Step 1: Write the failing test**

Create `internal/engine/audit_test.go`:

```go
package engine_test

import (
	"testing"
	"time"

	"github.com/jedrz/changegraph/internal/engine"
)

func TestSelectAuditSampleIsDeterministicAndBounded(t *testing.T) {
	candidates := []string{"c1", "c2", "c3", "c4", "c5", "c6", "c7", "c8", "c9", "c10"}
	s1 := engine.SelectAuditSample(candidates, 0.3, 42)
	s2 := engine.SelectAuditSample(candidates, 0.3, 42)
	if len(s1) != 3 {
		t.Fatalf("expected 3 sampled commits, got %d (%v)", len(s1), s1)
	}
	for i := range s1 {
		if s1[i] != s2[i] {
			t.Fatalf("expected deterministic sample: %v vs %v", s1, s2)
		}
	}
}

func TestValidateAndSummarizeAudits(t *testing.T) {
	bad := engine.AuditRecord{ID: "a1", HeadSHA: "h1", AuditorID: "jane", DefectFound: true, Cause: engine.CauseNone}
	if err := engine.ValidateAuditRecord(bad); err == nil {
		t.Fatalf("expected defect with CauseNone to be rejected")
	}

	records := []engine.AuditRecord{
		{ID: "a1", HeadSHA: "h1", MatchedClass: "refund_lib_swap", AuditorID: "jane", DefectFound: false, Cause: engine.CauseNone, RecordedAt: time.Now()},
		{ID: "a2", HeadSHA: "h2", MatchedClass: "refund_lib_swap", AuditorID: "jane", DefectFound: true, Cause: engine.CauseInadequateCheck, RecordedAt: time.Now()},
		{ID: "a3", HeadSHA: "h3", MatchedClass: "refund_lib_swap", AuditorID: "jane", DefectFound: true, Cause: engine.CauseWrongSpec, RecordedAt: time.Now()},
		{ID: "a4", HeadSHA: "h4", MatchedClass: "refund_lib_swap", AuditorID: "jane", DefectFound: false, Cause: engine.CauseNone, RecordedAt: time.Now()},
	}
	for _, r := range records {
		if err := engine.ValidateAuditRecord(r); err != nil {
			t.Fatalf("unexpected validation error for %+v: %v", r, err)
		}
	}

	summary := engine.SummarizeAudits(records)
	if summary.TotalAudited != 4 || summary.DefectsFound != 2 || summary.EscapeRate != 0.5 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
	if summary.ByCause[engine.CauseInadequateCheck] != 1 || summary.ByCause[engine.CauseWrongSpec] != 1 {
		t.Fatalf("unexpected cause breakdown: %+v", summary.ByCause)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/engine -count=1 -run "TestSelectAuditSample|TestValidateAndSummarizeAudits"`
Expected: FAIL to compile (`SelectAuditSample`, `AuditRecord` undefined).

- [ ] **Step 3: Write minimal implementation**

Create `internal/engine/audit.go`:

```go
package engine

import (
	"errors"
	"math"
	"math/rand"
	"sort"
	"strings"
	"time"
)

// EscapeCause classifies why an escaped defect passed automated verification.
type EscapeCause string

const (
	CauseNone            EscapeCause = "no_defect"
	CauseInadequateCheck EscapeCause = "inadequate_check"
	CauseWrongSpec       EscapeCause = "wrong_spec"
	CauseEnvAssumption   EscapeCause = "env_assumption_violated"
	CauseInfraFailure    EscapeCause = "verification_infra_failure"
)

// AuditRecord stores one non-blocking post-merge audit outcome.
type AuditRecord struct {
	ID           string      `json:"id"`
	HeadSHA      string      `json:"headSha"`
	MatchedClass string      `json:"matchedClass,omitempty"`
	AuditorID    string      `json:"auditorId"`
	DefectFound  bool        `json:"defectFound"`
	Cause        EscapeCause `json:"cause"`
	Notes        string      `json:"notes,omitempty"`
	RecordedAt   time.Time   `json:"recordedAt"`
}

// AuditSummary aggregates empirical escape rate and root causes across audited merges.
type AuditSummary struct {
	TotalAudited int                 `json:"totalAudited"`
	DefectsFound int                 `json:"defectsFound"`
	EscapeRate   float64             `json:"escapeRate"`
	ByCause      map[EscapeCause]int `json:"byCause"`
}

// ValidateAuditRecord checks required identity and cause consistency.
func ValidateAuditRecord(r AuditRecord) error {
	if strings.TrimSpace(r.ID) == "" || strings.TrimSpace(r.HeadSHA) == "" || strings.TrimSpace(r.AuditorID) == "" {
		return errors.New("audit id, headSha, and auditorId are required")
	}
	switch r.Cause {
	case CauseNone:
		if r.DefectFound {
			return errors.New("defectFound requires a non-empty escape cause")
		}
		return nil
	case CauseInadequateCheck, CauseWrongSpec, CauseEnvAssumption, CauseInfraFailure:
		if !r.DefectFound {
			return errors.New("escape cause requires defectFound=true")
		}
		return nil
	default:
		return errors.New("unknown escape cause")
	}
}

// SelectAuditSample returns a deterministic seeded subset of candidates at the requested sampling rate.
func SelectAuditSample(candidates []string, rate float64, seed int64) []string {
	if len(candidates) == 0 || rate <= 0 {
		return nil
	}
	if rate > 1 {
		rate = 1
	}
	pool := append([]string(nil), candidates...)
	sort.Strings(pool)
	rng := rand.New(rand.NewSource(seed))
	rng.Shuffle(len(pool), func(i, j int) { pool[i], pool[j] = pool[j], pool[i] })

	k := int(math.Round(float64(len(pool)) * rate))
	if k < 1 {
		k = 1
	}
	if k > len(pool) {
		k = len(pool)
	}
	sample := append([]string(nil), pool[:k]...)
	sort.Strings(sample)
	return sample
}

// SummarizeAudits computes escape rate and root-cause totals.
func SummarizeAudits(records []AuditRecord) AuditSummary {
	summary := AuditSummary{
		TotalAudited: len(records),
		ByCause:      map[EscapeCause]int{},
	}
	for _, r := range records {
		if r.DefectFound {
			summary.DefectsFound++
			summary.ByCause[r.Cause]++
		}
	}
	if summary.TotalAudited > 0 {
		summary.EscapeRate = float64(summary.DefectsFound) / float64(summary.TotalAudited)
	}
	return summary
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/engine -count=1`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/engine/audit.go internal/engine/audit_test.go
git commit -m "Add post-merge audit sampling, validation, and escape-cause summary."
```

---

### Task 2: Persist post-merge audits in SQLite (`internal/adapters/sqlite`)

**Files:**
- Create: `internal/adapters/sqlite/audit.go`
- Test: `internal/adapters/sqlite/audit_test.go`

**Interfaces:**
- Consumes: `sqlite.Store`, `engine.AuditRecord`, `engine.ValidateAuditRecord`
- Produces:
  - `func (s *Store) SaveAudit(ctx context.Context, rec engine.AuditRecord) error`
  - `func (s *Store) ListAudits(ctx context.Context) ([]engine.AuditRecord, error)`

- [ ] **Step 1: Write the failing test**

Create `internal/adapters/sqlite/audit_test.go`:

```go
package sqlite_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/jedrz/changegraph/internal/adapters/sqlite"
	"github.com/jedrz/changegraph/internal/engine"
)

func TestStoreSaveAndListAudits(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.New(ctx, filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatalf("sqlite.New: %v", err)
	}
	defer store.Close()

	rec := engine.AuditRecord{
		ID:           "aud-1",
		HeadSHA:      "abc123",
		MatchedClass: "refund_lib_swap",
		AuditorID:    "human:jane",
		DefectFound:  true,
		Cause:        engine.CauseInadequateCheck,
		Notes:        "property generator missed negative fee",
		RecordedAt:   time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC),
	}
	if err := store.SaveAudit(ctx, rec); err != nil {
		t.Fatalf("SaveAudit: %v", err)
	}

	got, err := store.ListAudits(ctx)
	if err != nil {
		t.Fatalf("ListAudits: %v", err)
	}
	if len(got) != 1 || got[0].ID != "aud-1" || got[0].Cause != engine.CauseInadequateCheck || !got[0].DefectFound {
		t.Fatalf("unexpected audits: %+v", got)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/adapters/sqlite -count=1 -run TestStoreSaveAndListAudits`
Expected: FAIL to compile (`SaveAudit`, `ListAudits` undefined).

- [ ] **Step 3: Write minimal implementation**

Create `internal/adapters/sqlite/audit.go`:

```go
package sqlite

import (
	"context"
	"time"

	"github.com/jedrz/changegraph/internal/engine"
)

func (s *Store) ensureAuditsTable(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS post_merge_audits (
	id TEXT PRIMARY KEY,
	head_sha TEXT NOT NULL,
	matched_class TEXT NOT NULL DEFAULT '',
	auditor_id TEXT NOT NULL,
	defect_found INTEGER NOT NULL,
	cause TEXT NOT NULL,
	notes TEXT NOT NULL DEFAULT '',
	recorded_at TEXT NOT NULL
)`)
	return err
}

// SaveAudit persists one validated post-merge audit record.
func (s *Store) SaveAudit(ctx context.Context, rec engine.AuditRecord) error {
	if err := engine.ValidateAuditRecord(rec); err != nil {
		return err
	}
	if err := s.ensureAuditsTable(ctx); err != nil {
		return err
	}
	if rec.RecordedAt.IsZero() {
		rec.RecordedAt = time.Now().UTC()
	}
	defect := 0
	if rec.DefectFound {
		defect = 1
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO post_merge_audits (id, head_sha, matched_class, auditor_id, defect_found, cause, notes, recorded_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		rec.ID, rec.HeadSHA, rec.MatchedClass, rec.AuditorID, defect, string(rec.Cause), rec.Notes, rec.RecordedAt.UTC().Format(time.RFC3339),
	)
	return err
}

// ListAudits returns all persisted post-merge audits in chronological order.
func (s *Store) ListAudits(ctx context.Context) ([]engine.AuditRecord, error) {
	if err := s.ensureAuditsTable(ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id, head_sha, matched_class, auditor_id, defect_found, cause, notes, recorded_at
FROM post_merge_audits
ORDER BY recorded_at ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []engine.AuditRecord
	for rows.Next() {
		var (
			rec    engine.AuditRecord
			defect int
			cause  string
			ts     string
		)
		if err := rows.Scan(&rec.ID, &rec.HeadSHA, &rec.MatchedClass, &rec.AuditorID, &defect, &cause, &rec.Notes, &ts); err != nil {
			return nil, err
		}
		rec.DefectFound = defect != 0
		rec.Cause = engine.EscapeCause(cause)
		if parsed, err := time.Parse(time.RFC3339, ts); err == nil {
			rec.RecordedAt = parsed
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/adapters/sqlite -count=1`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/adapters/sqlite/audit.go internal/adapters/sqlite/audit_test.go
git commit -m "Persist post-merge audit records in SQLite."
```

---

### Task 3: Multi-commit behavioral digest and boundary-drift detector (`internal/walk/digest.go`)

**Files:**
- Create: `internal/walk/digest.go`
- Test: `internal/walk/digest_test.go`

**Interfaces:**
- Consumes: `review.AssessmentDimension`
- Produces:
  - `type CommitSummary struct { HeadSHA string; Paths []string; Dimensions []review.AssessmentDimension; ContractChanges []string; RiskTitles []string }`
  - `type PathCount struct { Path string; Count int }`
  - `type BehavioralDigest struct { BaseSHA, HeadSHA string; CommitCount int; HotPaths []PathCount; DimensionCounts map[review.AssessmentDimension]int; ContractChanges, CrossBoundaryWarnings []string }`
  - `func BuildDigest(baseSHA, headSHA string, commits []CommitSummary) BehavioralDigest`

- [ ] **Step 1: Write the failing test**

Create `internal/walk/digest_test.go`:

```go
package walk_test

import (
	"testing"

	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/walk"
)

func TestBuildDigestAggregatesChangesAndDetectsCrossBoundaryDrift(t *testing.T) {
	commits := []walk.CommitSummary{
		{
			HeadSHA:         "c1",
			Paths:           []string{"payments/RefundService.java", "ledger/LedgerRepo.java"},
			Dimensions:      []review.AssessmentDimension{review.DimBehavior, review.DimContracts},
			ContractChanges: []string{"POST /refunds adds idempotencyKey"},
		},
		{
			HeadSHA:    "c2",
			Paths:      []string{"payments/RefundService.java", "ledger/LedgerRepo.java"},
			Dimensions: []review.AssessmentDimension{review.DimBehavior},
		},
		{
			HeadSHA:    "c3",
			Paths:      []string{"payments/RefundService.java", "ledger/LedgerRepo.java"},
			Dimensions: []review.AssessmentDimension{review.DimRuntime},
		},
	}

	d := walk.BuildDigest("sprint-start", "sprint-end", commits)
	if d.CommitCount != 3 {
		t.Fatalf("expected 3 commits, got %d", d.CommitCount)
	}
	if len(d.HotPaths) == 0 || d.HotPaths[0].Count != 3 {
		t.Fatalf("expected hot path count 3, got %+v", d.HotPaths)
	}
	if d.DimensionCounts[review.DimBehavior] != 2 || len(d.ContractChanges) != 1 {
		t.Fatalf("unexpected dimension/contract counts: %+v", d)
	}
	if len(d.CrossBoundaryWarnings) == 0 {
		t.Fatalf("expected cross-boundary coupling warning for repeated payments+ledger co-changes")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/walk -count=1 -run TestBuildDigest`
Expected: FAIL to compile (`BuildDigest`, `CommitSummary` undefined).

- [ ] **Step 3: Write minimal implementation**

Create `internal/walk/digest.go`:

```go
package walk

import (
	"fmt"
	"sort"
	"strings"

	"github.com/jedrz/changegraph/internal/review"
)

// CommitSummary is the per-change summary fed into a multi-commit system digest.
type CommitSummary struct {
	HeadSHA         string
	Paths           []string
	Dimensions      []review.AssessmentDimension
	ContractChanges []string
	RiskTitles      []string
}

// PathCount pairs a repository path with how many commits touched it in the window.
type PathCount struct {
	Path  string `json:"path"`
	Count int    `json:"count"`
}

// BehavioralDigest summarizes cross-change behavior, contracts, and component boundary drift.
type BehavioralDigest struct {
	BaseSHA               string                             `json:"baseSha"`
	HeadSHA               string                             `json:"headSha"`
	CommitCount           int                                `json:"commitCount"`
	HotPaths              []PathCount                        `json:"hotPaths"`
	DimensionCounts       map[review.AssessmentDimension]int `json:"dimensionCounts"`
	ContractChanges       []string                           `json:"contractChanges"`
	CrossBoundaryWarnings []string                           `json:"crossBoundaryWarnings"`
}

// BuildDigest aggregates a window of commits to preserve shared awareness and surface architectural drift.
func BuildDigest(baseSHA, headSHA string, commits []CommitSummary) BehavioralDigest {
	d := BehavioralDigest{
		BaseSHA:               baseSHA,
		HeadSHA:               headSHA,
		CommitCount:           len(commits),
		DimensionCounts:       map[review.AssessmentDimension]int{},
		ContractChanges:       []string{},
		CrossBoundaryWarnings: []string{},
	}

	pathHits := map[string]int{}
	pairHits := map[string]int{}

	for _, c := range commits {
		for _, dim := range c.Dimensions {
			d.DimensionCounts[dim]++
		}
		d.ContractChanges = append(d.ContractChanges, c.ContractChanges...)

		modules := map[string]bool{}
		for _, p := range c.Paths {
			pathHits[p]++
			modules[topModule(p)] = true
		}
		modList := make([]string, 0, len(modules))
		for m := range modules {
			modList = append(modList, m)
		}
		sort.Strings(modList)
		for i := 0; i < len(modList); i++ {
			for j := i + 1; j < len(modList); j++ {
				pairHits[modList[i]+" <-> "+modList[j]]++
			}
		}
	}

	for p, cnt := range pathHits {
		d.HotPaths = append(d.HotPaths, PathCount{Path: p, Count: cnt})
	}
	sort.Slice(d.HotPaths, func(i, j int) bool {
		if d.HotPaths[i].Count != d.HotPaths[j].Count {
			return d.HotPaths[i].Count > d.HotPaths[j].Count
		}
		return d.HotPaths[i].Path < d.HotPaths[j].Path
	})

	sort.Strings(d.ContractChanges)

	for pair, cnt := range pairHits {
		if cnt >= 3 {
			d.CrossBoundaryWarnings = append(d.CrossBoundaryWarnings, fmt.Sprintf("%s co-changed in %d commits", pair, cnt))
		}
	}
	sort.Strings(d.CrossBoundaryWarnings)
	return d
}

func topModule(p string) string {
	clean := strings.TrimPrefix(strings.ReplaceAll(p, "\\", "/"), "./")
	if head, _, ok := strings.Cut(clean, "/"); ok {
		return head
	}
	return clean
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/walk -count=1`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/walk/digest.go internal/walk/digest_test.go
git commit -m "Add multi-commit behavioral digest and cross-boundary drift detection."
```

---

### Task 4: Wire `changegraph audit` CLI subcommand (`record` and `summary`)

**Files:**
- Create: `internal/cli/audit.go`
- Modify: `internal/cli/root.go:135-148`
- Test: `internal/cli/audit_test.go`

**Interfaces:**
- Consumes: `sqlite.Store` (`SaveAudit`, `ListAudits`), `engine.AuditRecord`, `engine.SummarizeAudits`, `cli.Dependencies`
- Produces:
  - `func NewAuditCommand(deps Dependencies) *cobra.Command` registered on `cli.NewRoot`

- [ ] **Step 1: Write the failing test**

Create `internal/cli/audit_test.go`:

```go
package cli_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/jedrz/changegraph/internal/cli"
	"github.com/jedrz/changegraph/internal/engine"
)

func TestAuditRecordAndSummaryCommands(t *testing.T) {
	stateDir := t.TempDir()
	var buf bytes.Buffer
	root := cli.NewRoot(cli.Dependencies{Stdout: &buf})
	root.SetArgs([]string{
		"--state-dir", stateDir,
		"audit", "record",
		"--id", "aud-1",
		"--head", "sha-1",
		"--class", "refund_lib_swap",
		"--auditor", "human:jane",
		"--defect",
		"--cause", "wrong_spec",
		"--notes", "currency rounding unspecified",
	})
	if err := root.Execute(); err != nil {
		t.Fatalf("audit record: %v", err)
	}

	buf.Reset()
	root = cli.NewRoot(cli.Dependencies{Stdout: &buf})
	root.SetArgs([]string{"--state-dir", stateDir, "audit", "summary"})
	if err := root.Execute(); err != nil {
		t.Fatalf("audit summary: %v", err)
	}

	var summary engine.AuditSummary
	if err := json.Unmarshal(buf.Bytes(), &summary); err != nil {
		t.Fatalf("unmarshal summary: %v (%s)", err, buf.String())
	}
	if summary.TotalAudited != 1 || summary.DefectsFound != 1 || summary.ByCause[engine.CauseWrongSpec] != 1 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/cli -count=1 -run TestAuditRecordAndSummary`
Expected: FAIL (`unknown command "audit"`).

- [ ] **Step 3: Write minimal implementation**

Create `internal/cli/audit.go`:

```go
package cli

import (
	"os"
	"path/filepath"
	"time"

	"github.com/jedrz/changegraph/internal/adapters/sqlite"
	"github.com/jedrz/changegraph/internal/engine"
	"github.com/spf13/cobra"
)

// NewAuditCommand exposes non-blocking post-merge audit recording and summary reporting.
func NewAuditCommand(deps Dependencies) *cobra.Command {
	auditCmd := &cobra.Command{
		Use:   "audit",
		Short: "Record and summarize non-blocking post-merge audits",
	}

	var (
		id, head, class, auditor, cause, notes string
		defect                                 bool
	)
	recordCmd := &cobra.Command{
		Use:   "record",
		Short: "Record one post-merge audit outcome",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmdContext(cmd)
			dir, err := auditStateDir(cmd)
			if err != nil {
				return err
			}
			store, err := sqlite.New(ctx, filepath.Join(dir, "state.db"))
			if err != nil {
				return failed("STATE", err.Error(), "check --state-dir permissions")
			}
			defer store.Close()

			c := engine.EscapeCause(cause)
			if c == "" && !defect {
				c = engine.CauseNone
			}
			rec := engine.AuditRecord{
				ID:           id,
				HeadSHA:      head,
				MatchedClass: class,
				AuditorID:    auditor,
				DefectFound:  defect,
				Cause:        c,
				Notes:        notes,
				RecordedAt:   time.Now().UTC(),
			}
			if err := store.SaveAudit(ctx, rec); err != nil {
				return usage(err.Error())
			}
			return writeJSON(writer(cmd, deps), rec)
		},
	}
	recordCmd.Flags().StringVar(&id, "id", "", "audit record id")
	recordCmd.Flags().StringVar(&head, "head", "", "audited merge HEAD SHA")
	recordCmd.Flags().StringVar(&class, "class", "", "authorized class name")
	recordCmd.Flags().StringVar(&auditor, "auditor", "", "auditor identifier")
	recordCmd.Flags().BoolVar(&defect, "defect", false, "whether an escaped defect was found")
	recordCmd.Flags().StringVar(&cause, "cause", "", "escape cause (inadequate_check|wrong_spec|env_assumption_violated|verification_infra_failure|no_defect)")
	recordCmd.Flags().StringVar(&notes, "notes", "", "audit notes")

	summaryCmd := &cobra.Command{
		Use:   "summary",
		Short: "Summarize recorded post-merge audits",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmdContext(cmd)
			dir, err := auditStateDir(cmd)
			if err != nil {
				return err
			}
			store, err := sqlite.New(ctx, filepath.Join(dir, "state.db"))
			if err != nil {
				return failed("STATE", err.Error(), "check --state-dir permissions")
			}
			defer store.Close()

			records, err := store.ListAudits(ctx)
			if err != nil {
				return failed("STATE", err.Error(), "check --state-dir database")
			}
			return writeJSON(writer(cmd, deps), engine.SummarizeAudits(records))
		},
	}

	auditCmd.AddCommand(recordCmd, summaryCmd)
	return auditCmd
}

func auditStateDir(cmd *cobra.Command) (string, error) {
	dir, _ := cmd.Flags().GetString("state-dir")
	if dir == "" {
		repo, err := repoPath(cmd)
		if err != nil {
			return "", err
		}
		dir, err = statePath(cmd, repo)
		if err != nil {
			return "", err
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", failed("STATE", err.Error(), "check --state-dir permissions")
	}
	return dir, nil
}
```

Register `NewAuditCommand(deps)` inside `root.AddCommand(...)` in `internal/cli/root.go`.

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/cli -count=1`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/cli/audit.go internal/cli/audit_test.go internal/cli/root.go
git commit -m "Add changegraph audit record and summary CLI commands."
```

---

### Task 5: Wire `changegraph digest` CLI subcommand for multi-commit windows

**Files:**
- Create: `internal/cli/digest.go`
- Modify: `internal/cli/root.go:135-148`
- Test: `internal/cli/digest_test.go`

**Interfaces:**
- Consumes: `walk.CommitSummary`, `walk.BuildDigest`, `cli.Dependencies`
- Produces:
  - `func ParseGitLogNumstat(baseSHA, headSHA, logOutput string) walk.BehavioralDigest`
  - `func NewDigestCommand(deps Dependencies) *cobra.Command` registered on `cli.NewRoot`

- [ ] **Step 1: Write the failing test**

Create `internal/cli/digest_test.go`:

```go
package cli_test

import (
	"testing"

	"github.com/jedrz/changegraph/internal/cli"
)

func TestParseGitLogNumstatProducesDigestAndBoundaryWarnings(t *testing.T) {
	raw := "" +
		"COMMIT:c1\npayments/RefundService.java\nledger/LedgerRepo.java\n" +
		"COMMIT:c2\npayments/RefundService.java\nledger/LedgerRepo.java\n" +
		"COMMIT:c3\npayments/RefundService.java\nledger/LedgerRepo.java\n"

	d := cli.ParseGitLogNumstat("base-sha", "head-sha", raw)
	if d.CommitCount != 3 {
		t.Fatalf("expected 3 commits, got %d", d.CommitCount)
	}
	if len(d.CrossBoundaryWarnings) != 1 {
		t.Fatalf("expected 1 cross-boundary warning, got %v", d.CrossBoundaryWarnings)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/cli -count=1 -run TestParseGitLogNumstat`
Expected: FAIL to compile (`undefined: cli.ParseGitLogNumstat`).

- [ ] **Step 3: Write minimal implementation**

Create `internal/cli/digest.go`:

```go
package cli

import (
	"os/exec"
	"strings"

	"github.com/jedrz/changegraph/internal/walk"
	"github.com/spf13/cobra"
)

// ParseGitLogNumstat parses `git log --pretty=format:COMMIT:%H --name-only` into a BehavioralDigest.
func ParseGitLogNumstat(baseSHA, headSHA, logOutput string) walk.BehavioralDigest {
	var (
		commits []walk.CommitSummary
		current *walk.CommitSummary
	)
	for _, line := range strings.Split(logOutput, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if sha, ok := strings.CutPrefix(line, "COMMIT:"); ok {
			if current != nil {
				commits = append(commits, *current)
			}
			current = &walk.CommitSummary{HeadSHA: sha}
			continue
		}
		if current != nil {
			current.Paths = append(current.Paths, line)
		}
	}
	if current != nil {
		commits = append(commits, *current)
	}
	return walk.BuildDigest(baseSHA, headSHA, commits)
}

// NewDigestCommand prints a multi-commit behavioral and boundary-drift digest as JSON.
func NewDigestCommand(deps Dependencies) *cobra.Command {
	var baseSHA, headSHA string
	cmd := &cobra.Command{
		Use:   "digest",
		Short: "Summarize multi-commit hot paths and cross-boundary drift between two revisions",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmdContext(cmd)
			repo, err := repoPath(cmd)
			if err != nil {
				return err
			}
			if strings.TrimSpace(baseSHA) == "" || strings.TrimSpace(headSHA) == "" {
				return usage("pass --base and --head revisions")
			}
			out, err := exec.CommandContext(ctx, "git", "-C", repo, "log", "--pretty=format:COMMIT:%H", "--name-only", baseSHA+".."+headSHA).Output()
			if err != nil {
				return failed("GIT", err.Error(), "verify --repo, --base, and --head")
			}
			digest := ParseGitLogNumstat(baseSHA, headSHA, string(out))
			return writeJSON(writer(cmd, deps), digest)
		},
	}
	cmd.Flags().StringVar(&baseSHA, "base", "", "start revision (exclusive)")
	cmd.Flags().StringVar(&headSHA, "head", "HEAD", "end revision (inclusive)")
	return cmd
}
```

Register `NewDigestCommand(deps)` inside `root.AddCommand(...)` in `internal/cli/root.go`.

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/cli -count=1`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/cli/digest.go internal/cli/digest_test.go internal/cli/root.go
git commit -m "Add changegraph digest command for multi-commit drift summaries."
```
