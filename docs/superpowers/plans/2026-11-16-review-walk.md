# Review Walk Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** One Java change becomes a reviewable session: the index builds the base graph, OpenRouter annotates it, and the TUI flips full-screen cards from the summary through hunks to one human decision.

**Architecture:** `internal/walk` owns the pure graph, annotation, diff, and deck. `cmd/changegraph` indexes, calls the model through `ModelGate`, and stores the graph with `ApplyAuthoredGraph`. The `tui` command draws `internal/tui.Deck` from that graph and git blobs. Hunks are a projection, not nodes. `VerifyAuthorGraph` is not on this path: it rewrites `TOOL` to `AGENT` and drops nodes that have no source ref, including `q-annotation`.

**Tech Stack:** Go 1.27, Bubble Tea v2, existing `analysis.ModelClient` / `ModelGate`, SQLite session store, `internal/source/git.Reader`.

## Global Constraints

- One `change` id `ch` and one `behavior` per changed file, ids `f1`…`fN` sorted by path and stable across runs.
- Edge is `ch affects fN`. No `architecture` nodes. Six assessments stay `not_analyzed`. The model does not change them.
- File provenance before annotation is `TOOL` / `FACT`. Annotation provenance is `AGENT` with `INTERPRETATION` or `HYPOTHESIS`. `q-annotation` is `TOOL` / `UNKNOWN`.
- `Hunk` is not a node and is not stored.
- Prompt packet starts a new batch when the next file would pass 12000 characters. At most 20 symbol names. Diff in the prompt is cut after 80 lines and then `truncated` is true.
- Annotation output tokens: `CHANGEGRAPH_MODEL_MAX_TOKENS`, or 2000 when unset. Other model calls keep the default 256.
- The call goes through `ModelGate`. Missing key or model → `unconfigured`. Budget `0` or a quote that does not cover → `pricing_unavailable`. No HTTP in those cases.
- A bad batch is dropped whole. Earlier successful batches stay. The last successful batch wins the `ch` summary.
- `q-annotation` exists unless every batch succeeded. Its summary starts with one of `unconfigured`, `pricing_unavailable`, `batch_rejected`, `provider_error`. A later run rebuilds the graph, so the node is not duplicated. Zero Java files: base graph, no model call, no `q-annotation`, annotation text `ok`.
- Exit code is non-zero only when the base graph was not stored. Annotation failure still exits 0.
- `agent` stdout JSON has `base`, `head`, `nodes`, `files`, `annotation` (`ok` or the `q-annotation` summary).
- `ApplyAuthoredGraph` copies the aggregate and replaces the graph. `SessionAggregate.Decisions` stay. Another SHA stays on the existing invalidation.
- The screen is one card. Order: `ch` summary, each `risk` by id, each `question` by id (including `q-annotation`), hunks of `f1`…`fN`, one decision for `ch`. Zero files: summary and decision only.
- The agent line on a hunk is the first line of that file's summary, or the path when the summary is empty. The model describes files, not hunks.
- Hunks come from a unified diff split on `@@`. A missing side is an empty block. A file with no diff lines gets one card whose body is `brak diffa`.
- A hunk header is at most 4 lines. Body longer than the free rows, including wrapped lines, continues on the next card marked `ciąg dalszy`. Summary, risk, and question cards split the same way. No card scrolls.
- Up/down move cards. Up on the first card and down on the last card do nothing. Resize re-slices and stays on the card that contains the same source line. Summary, risk, question, and decision stay the same kind.
- `v` on a hunk cycles `DIFF` → `BASE` → `HEAD` → `DIFF` for the same line range. Elsewhere `v` changes nothing. Default mode is `DIFF`.
- Bytes come from git for the side, path, and hash on `SourceRef`. A hash mismatch shows an error on that file's cards and does not read the worktree.
- `r` jumps to the decision card and does not save. Save is the existing form's explicit submit, author `HUMAN`, target `ch`. It does not change the agent summary. A save error keeps the form text and shows the engine error.
- Columns, category lenses, coverage, Spring/Kafka detectors, worker checkpoint, export, and a live OpenRouter test are out of this slice.
- Spec: `docs/superpowers/specs/2026-11-16-review-walk-design.md`.

## File structure

- Create `internal/walk/graph.go` — base graph from indexed file sides.
- Create `internal/walk/diff.go` — prompt diff and unified hunks.
- Create `internal/walk/annotate.go` — packets, JSON checks, merge, `q-annotation`, `Annotate`.
- Create `internal/walk/price.go` — ceiling quote for one annotation call.
- Create `internal/walk/load.go` — read git blobs and check sha256 against `SourceRef`.
- Create `internal/walk/deck.go` — card projection.
- Create tests beside those files.
- Modify `cmd/changegraph/author_cgo.go` — store the base graph, annotate, print the JSON result. Do not call `VerifyAuthorGraph`.
- Modify `cmd/changegraph/review.go` — pass the model client; open `tui.Deck`.
- Modify `cmd/changegraph/app.go` — annotation token default 2000 only for this call.
- Create `internal/tui/deck.go` — full-screen card model over `walk.Deck`.
- Create `internal/tui/deck_test.go`.

---

### Task 1: Base graph

**Files:**
- Create: `internal/walk/graph.go`
- Test: `internal/walk/graph_test.go`

**Interfaces:**
- Consumes: `review.SnapshotRef`, `review.RequiredAssessmentDimensions`
- Produces:
  ```go
  type SideText struct { Hash, Text string }
  type Indexed struct {
      Path    string
      Before  *SideText
      After   *SideText
      Symbols []string
  }
  func BaseGraph(snap review.SnapshotRef, files []Indexed) review.Graph
  ```

- [ ] **Step 1: Write the failing test**

Create `internal/walk/graph_test.go`:

```go
package walk

import (
	"testing"

	"github.com/jedrz/changegraph/internal/review"
)

func TestBaseGraph(t *testing.T) {
	snap := review.SnapshotRef{RepoID: "repo", BaseSHA: "aaa", HeadSHA: "bbb"}
	g := BaseGraph(snap, []Indexed{
		{Path: "b/B.java", After: &SideText{Hash: "hb", Text: "class B {}"}},
		{Path: "a/A.java", Before: &SideText{Hash: "ha0", Text: "class A {}"}, After: &SideText{Hash: "ha1", Text: "class A { int x; }"}},
	})
	if g.GraphID != "g-indexed" || len(g.Nodes) != 3 || len(g.Assessments) != 6 {
		t.Fatalf("shape %+v nodes %d assessments %d", g.GraphID, len(g.Nodes), len(g.Assessments))
	}
	if g.Nodes[0].ID != "ch" || g.Nodes[0].Type != review.NodeTypeChange || g.Nodes[0].Title != "Indexed Java change" {
		t.Fatalf("change %+v", g.Nodes[0])
	}
	if g.Nodes[0].Summary != "2 Java files between aaa and bbb" {
		t.Fatalf("summary %q", g.Nodes[0].Summary)
	}
	if g.Nodes[1].ID != "f1" || g.Nodes[1].Title != "a/A.java" || g.Nodes[1].Before.Side != review.SideBase || g.Nodes[1].After.ContentHash != "ha1" {
		t.Fatalf("f1 %+v", g.Nodes[1])
	}
	if g.Nodes[2].ID != "f2" || g.Nodes[2].Before != nil || g.Nodes[2].After.Side != review.SideHead {
		t.Fatalf("f2 %+v", g.Nodes[2])
	}
	if g.Nodes[1].Provenance.AuthorKind != review.AuthorTool || g.Nodes[1].Provenance.Status != review.StatusFact {
		t.Fatalf("provenance %+v", g.Nodes[1].Provenance)
	}
	if len(g.Edges) != 2 || g.Edges[0].FromID != "ch" || g.Edges[0].Relation != "affects" || g.Edges[0].ToID != "f1" {
		t.Fatalf("edges %+v", g.Edges)
	}
	for _, a := range g.Assessments {
		if a.Status != review.ImpactNotAnalyzed {
			t.Fatalf("assessment %+v", a)
		}
	}
	for _, n := range g.Nodes {
		if n.Type == review.NodeTypeArchitecture {
			t.Fatal("architecture node")
		}
	}
	if diags := review.ValidateStructure(g); len(diags) != 0 {
		t.Fatalf("diags %+v", diags)
	}
	empty := BaseGraph(snap, nil)
	if len(empty.Nodes) != 1 || empty.Nodes[0].Summary != "0 Java files between aaa and bbb" {
		t.Fatalf("empty %+v", empty.Nodes)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/walk -count=1 -run TestBaseGraph`

Expected: FAIL with `undefined: BaseGraph`

- [ ] **Step 3: Write minimal implementation**

Create `internal/walk/graph.go`:

```go
package walk

import (
	"fmt"
	"sort"

	"github.com/jedrz/changegraph/internal/review"
)

// SideText is one snapshot side of a changed Java file.
type SideText struct {
	Hash string
	Text string
}

// Indexed is one changed path. Symbols are the names later packed for the model.
type Indexed struct {
	Path    string
	Before  *SideText
	After   *SideText
	Symbols []string
}

// BaseGraph builds the review graph for one snapshot. Ids follow sorted paths.
// Hunks are not nodes. Assessments stay not_analyzed.
func BaseGraph(snap review.SnapshotRef, files []Indexed) review.Graph {
	sorted := append([]Indexed(nil), files...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Path < sorted[j].Path })
	prov := review.Provenance{
		AuthorKind:    review.AuthorTool,
		AuthorID:      "index",
		SchemaVersion: "1.0",
		Snapshot:      snap,
		Status:        review.StatusFact,
	}
	g := review.Graph{
		SchemaVersion: "1.0",
		GraphID:       "g-indexed",
		Snapshot:      snap,
		Completeness:  "partial",
		Nodes: []review.Node{{
			ID:         "ch",
			Type:       review.NodeTypeChange,
			Title:      "Indexed Java change",
			Summary:    fmt.Sprintf("%d Java files between %s and %s", len(sorted), snap.BaseSHA, snap.HeadSHA),
			Provenance: prov,
		}},
	}
	for i, file := range sorted {
		id := fmt.Sprintf("f%d", i+1)
		node := review.Node{
			ID: id, Type: review.NodeTypeBehavior, Title: file.Path, Provenance: prov,
		}
		if file.Before != nil {
			ref := sideRef(snap, review.SideBase, file.Path, file.Before.Hash)
			node.Before = &ref
		}
		if file.After != nil {
			ref := sideRef(snap, review.SideHead, file.Path, file.After.Hash)
			node.After = &ref
		}
		g.Nodes = append(g.Nodes, node)
		g.Edges = append(g.Edges, review.Edge{
			ID:         "edge-ch-affects-" + id,
			FromID:     "ch",
			Relation:   "affects",
			ToID:       review.NodeID(id),
			Provenance: prov,
		})
	}
	for _, dim := range review.RequiredAssessmentDimensions() {
		g.Assessments = append(g.Assessments, review.Assessment{Dimension: dim, Status: review.ImpactNotAnalyzed})
	}
	return g
}

func sideRef(snap review.SnapshotRef, side review.Side, path, hash string) review.SourceRef {
	return review.SourceRef{Snapshot: snap, Side: side, Path: path, ContentHash: hash}
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/walk -count=1 -run TestBaseGraph`

Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/walk/graph.go internal/walk/graph_test.go
git commit -m "$(cat <<'EOF'
Add the indexed base review graph.

EOF
)"
```

---

### Task 2: Prompt packets and batch rejection

**Files:**
- Create: `internal/walk/diff.go`
- Create: `internal/walk/annotate.go`
- Test: `internal/walk/annotate_test.go`

**Interfaces:**
- Consumes: `BaseGraph`, `Indexed`
- Produces:
  ```go
  func PromptDiff(before, after string) (text string, truncated bool)
  type Batch struct {
      Files []BatchFile
  }
  type BatchFile struct {
      ID, Path, Diff string
      Symbols        []string
      BeforeHash     string
      AfterHash      string
      Truncated      bool
  }
  func BuildPackets(files []Indexed, ids map[string]string) []Batch
  func ParseBatch(raw string, packet Batch) (Note, error)
  type Note struct {
      Change    *NoteText
      Files     []NoteFile
      Risks     []NoteRisk
      Questions []NoteRisk
  }
  ```

- [ ] **Step 1: Write the failing test**

Create `internal/walk/annotate_test.go`:

```go
package walk

import "testing"

func TestPacketsAndParse(t *testing.T) {
	body := ""
	for i := 0; i < 30; i++ {
		body += "line\n"
	}
	files := []Indexed{{
		Path: "A.java",
		Before: &SideText{Hash: "b", Text: "a"},
		After:  &SideText{Hash: "h", Text: body},
		Symbols: func() []string {
			out := make([]string, 25)
			for i := range out {
				out[i] = "S"
			}
			return out
		}(),
	}}
	packets := BuildPackets(files, map[string]string{"A.java": "f1"})
	if len(packets) != 1 || len(packets[0].Files) != 1 {
		t.Fatalf("packets %+v", packets)
	}
	file := packets[0].Files[0]
	if file.ID != "f1" || len(file.Symbols) != 20 || !file.Truncated {
		t.Fatalf("file %+v", file)
	}
	if _, err := ParseBatch(`{"schemaVersion":"1.0","files":[{"id":"f1","summary":"renamed","status":"interpretation"}]}`, packets[0]); err != nil {
		t.Fatal(err)
	}
	cases := []string{
		`{"schemaVersion":"1.0","files":[{"id":"nope","summary":"x","status":"interpretation"}]}`,
		`{"schemaVersion":"1.0","files":[{"id":"f1","summary":"x","status":"interpretation","path":"other.java"}]}`,
		`{"schemaVersion":"1.0","files":[{"id":"f1","summary":"x"}]}`,
		`{"schemaVersion":"1.0","authorKind":"HUMAN","files":[{"id":"f1","summary":"x","status":"interpretation"}]}`,
		`{"schemaVersion":"1.0","files":[{"id":"f1","summary":"x","status":"PASSED"}]}`,
		`not-json`,
	}
	for _, raw := range cases {
		if _, err := ParseBatch(raw, packets[0]); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	huge := Indexed{Path: "wide.java", After: &SideText{Hash: "h", Text: long('x', 12000)}}
	small := Indexed{Path: "tiny.java", After: &SideText{Hash: "h", Text: "class T {}"}}
	split := BuildPackets([]Indexed{huge, small}, map[string]string{"wide.java": "f1", "tiny.java": "f2"})
	if len(split) != 2 {
		t.Fatalf("split %d", len(split))
	}
}

func long(c byte, n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = c
	}
	return string(b)
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/walk -count=1 -run TestPacketsAndParse`

Expected: FAIL with `undefined: BuildPackets`

- [ ] **Step 3: Write minimal implementation**

Create `internal/walk/diff.go` with `PromptDiff` only. Task 7 adds `Unified` to this file.

```go
package walk

import "strings"

// PromptDiff is the model-facing diff. The 81st line is omitted and truncated is true.
func PromptDiff(before, after string) (string, bool) {
	var lines []string
	if before != after {
		for _, line := range strings.Split(before, "\n") {
			lines = append(lines, "-"+line)
		}
		for _, line := range strings.Split(after, "\n") {
			lines = append(lines, "+"+line)
		}
	}
	truncated := len(lines) > 80
	if truncated {
		lines = lines[:80]
	}
	return strings.Join(lines, "\n"), truncated
}
```

Create `internal/walk/annotate.go` with the packet and parser types. `Merge` and `Annotate` arrive in later tasks; do not add them here.

```go
package walk

import (
	"encoding/json"
	"fmt"
	"strings"
)

const (
	packetChars = 12000
	symbolCap   = 20
	diffLines   = 80
)

// Batch is one model prompt.
type Batch struct {
	Files []BatchFile
}

// BatchFile is one changed path inside a prompt.
type BatchFile struct {
	ID         string   `json:"id"`
	Path       string   `json:"path"`
	Symbols    []string `json:"symbols"`
	BeforeHash string   `json:"beforeHash,omitempty"`
	AfterHash  string   `json:"afterHash,omitempty"`
	Diff       string   `json:"diff"`
	Truncated  bool     `json:"truncated"`
}

// Note is one accepted model document.
type Note struct {
	Change    *NoteText
	Files     []NoteFile
	Risks     []NoteRisk
	Questions []NoteRisk
}

// NoteText is the change summary.
type NoteText struct {
	ID      string
	Summary string
}

// NoteFile is one file annotation.
type NoteFile struct {
	ID      string
	Summary string
	Status  string
}

// NoteRisk is a risk or a question. Empty Status on a question means hypothesis.
type NoteRisk struct {
	ID       string
	Title    string
	Summary  string
	TargetID string
	Status   string
}

// BuildPackets groups files so each JSON prompt stays within packetChars.
func BuildPackets(files []Indexed, ids map[string]string) []Batch {
	var batches []Batch
	var cur Batch
	used := 2
	for _, file := range files {
		item := batchFile(file, ids[file.Path])
		raw, err := json.Marshal(item)
		if err != nil {
			continue
		}
		if used+len(raw) > packetChars && len(cur.Files) > 0 {
			batches = append(batches, cur)
			cur = Batch{}
			used = 2
		}
		cur.Files = append(cur.Files, item)
		used += len(raw) + 1
	}
	if len(cur.Files) > 0 {
		batches = append(batches, cur)
	}
	return batches
}

func batchFile(file Indexed, id string) BatchFile {
	var before, after string
	out := BatchFile{ID: id, Path: file.Path}
	if file.Before != nil {
		before = file.Before.Text
		out.BeforeHash = file.Before.Hash
	}
	if file.After != nil {
		after = file.After.Text
		out.AfterHash = file.After.Hash
	}
	out.Diff, out.Truncated = PromptDiff(before, after)
	n := symbolCap
	if len(file.Symbols) < n {
		n = len(file.Symbols)
	}
	out.Symbols = append([]string(nil), file.Symbols[:n]...)
	return out
}

type rawNote struct {
	SchemaVersion string `json:"schemaVersion"`
	AuthorKind    string `json:"authorKind"`
	Change        *struct {
		ID      string `json:"id"`
		Summary string `json:"summary"`
	} `json:"change"`
	Files []struct {
		ID      string `json:"id"`
		Path    string `json:"path"`
		Summary string `json:"summary"`
		Status  string `json:"status"`
	} `json:"files"`
	Risks []rawLink `json:"risks"`
	Questions []rawLink `json:"questions"`
}

type rawLink struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Summary  string `json:"summary"`
	TargetID string `json:"targetId"`
	Status   string `json:"status"`
	Path     string `json:"path"`
}

// ParseBatch accepts one model document for this packet only.
func ParseBatch(raw string, packet Batch) (Note, error) {
	var doc rawNote
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return Note{}, err
	}
	if doc.SchemaVersion != "1.0" {
		return Note{}, fmt.Errorf("schema")
	}
	if strings.EqualFold(doc.AuthorKind, "HUMAN") {
		return Note{}, fmt.Errorf("HUMAN")
	}
	known := map[string]string{}
	for _, file := range packet.Files {
		known[file.ID] = file.Path
	}
	var note Note
	if doc.Change != nil {
		if doc.Change.ID != "ch" {
			return Note{}, fmt.Errorf("change id")
		}
		note.Change = &NoteText{ID: "ch", Summary: doc.Change.Summary}
	}
	for _, file := range doc.Files {
		path, ok := known[file.ID]
		if !ok || (file.Path != "" && file.Path != path) || file.Status == "" || strings.EqualFold(file.Status, "PASSED") {
			return Note{}, fmt.Errorf("file")
		}
		if file.Status != "interpretation" && file.Status != "hypothesis" {
			return Note{}, fmt.Errorf("status")
		}
		note.Files = append(note.Files, NoteFile{ID: file.ID, Summary: file.Summary, Status: file.Status})
	}
	for _, risk := range doc.Risks {
		if _, ok := known[risk.TargetID]; !ok && risk.TargetID != "ch" {
			return Note{}, fmt.Errorf("target")
		}
		if risk.Status == "" || strings.EqualFold(risk.Status, "PASSED") || (risk.Status != "interpretation" && risk.Status != "hypothesis") {
			return Note{}, fmt.Errorf("risk")
		}
		if strings.Contains(risk.ID, "/") || risk.ID == "ch" || known[risk.ID] != "" {
			return Note{}, fmt.Errorf("id")
		}
		note.Risks = append(note.Risks, NoteRisk{ID: risk.ID, Title: risk.Title, Summary: risk.Summary, TargetID: risk.TargetID, Status: risk.Status})
	}
	for _, q := range doc.Questions {
		if _, ok := known[q.TargetID]; !ok && q.TargetID != "ch" {
			return Note{}, fmt.Errorf("target")
		}
		if strings.EqualFold(q.Status, "PASSED") || strings.Contains(q.ID, "/") || q.ID == "ch" || known[q.ID] != "" {
			return Note{}, fmt.Errorf("question")
		}
		if q.Status == "" {
			q.Status = "hypothesis"
		}
		if q.Status != "interpretation" && q.Status != "hypothesis" {
			return Note{}, fmt.Errorf("question status")
		}
		note.Questions = append(note.Questions, NoteRisk{ID: q.ID, Title: q.Title, Summary: q.Summary, TargetID: q.TargetID, Status: q.Status})
	}
	return note, nil
}
```

`diffLines` in the constraint list is the cap inside `PromptDiff`. The constant in `annotate.go` named `diffLines` is unused. Delete that constant from the implementation above before committing so `go test` stays clean. The cap 80 lives only in `PromptDiff`.

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/walk -count=1 -run TestPacketsAndParse`

Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/walk/diff.go internal/walk/annotate.go internal/walk/annotate_test.go
git commit -m "$(cat <<'EOF'
Reject model batches that leave the indexed files.

EOF
)"
```

---

### Task 3: Merge and q-annotation

**Files:**
- Modify: `internal/walk/annotate.go`
- Test: `internal/walk/merge_test.go`

**Interfaces:**
- Consumes: `Note`, `BaseGraph`
- Produces:
  ```go
  func Merge(g review.Graph, note Note) (review.Graph, error)
  func PutAnnotation(g review.Graph, code string, fileIDs []string) review.Graph
  func DropAnnotation(g review.Graph) review.Graph
  ```
  `Merge` returns an error when a new id collides with a node already in `g`. The caller drops that whole note.

- [ ] **Step 1: Write the failing test**

Create `internal/walk/merge_test.go`:

```go
package walk

import (
	"strings"
	"testing"

	"github.com/jedrz/changegraph/internal/review"
)

func TestMerge(t *testing.T) {
	snap := review.SnapshotRef{RepoID: "repo", BaseSHA: "aaa", HeadSHA: "bbb"}
	base := BaseGraph(snap, []Indexed{
		{Path: "a/A.java", Before: &SideText{Hash: "0"}, After: &SideText{Hash: "1"}},
		{Path: "b/B.java", After: &SideText{Hash: "2"}},
	})
	first, err := Merge(base, Note{
		Change: &NoteText{ID: "ch", Summary: "first line is the title\nrest"},
		Files:  []NoteFile{{ID: "f1", Summary: "A changed", Status: "interpretation"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	second, err := Merge(first, Note{
		Change: &NoteText{ID: "ch", Summary: "second wins"},
		Risks:  []NoteRisk{{ID: "r1", Title: "race", Summary: "shared map", TargetID: "f1", Status: "hypothesis"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	ch := nodeByID(t, second, "ch")
	if ch.Title != "second wins" || ch.Provenance.AuthorKind != review.AuthorAgent {
		t.Fatalf("change %+v", ch)
	}
	if nodeByID(t, second, "f1").Summary != "A changed" || nodeByID(t, second, "f1").Provenance.Status != review.StatusInterpretation {
		t.Fatal(nodeByID(t, second, "f1"))
	}
	if nodeByID(t, second, "f2").Provenance.AuthorKind != review.AuthorTool {
		t.Fatal("f2 provenance changed")
	}
	if !hasEdge(second, "r1", "supports", "f1") {
		t.Fatalf("edges %+v", second.Edges)
	}
	if _, err := Merge(second, Note{Risks: []NoteRisk{{ID: "f1", Title: "x", Summary: "x", TargetID: "ch", Status: "hypothesis"}}}); err == nil {
		t.Fatal("collision accepted")
	}
	failed := PutAnnotation(base, "batch_rejected", []string{"f2"})
	q := nodeByID(t, failed, "q-annotation")
	if !strings.HasPrefix(q.Summary, "batch_rejected") || !strings.Contains(q.Summary, "f2") || q.Provenance.AuthorKind != review.AuthorTool {
		t.Fatalf("question %+v", q)
	}
	if !hasEdge(failed, "ch", "raises_question", "q-annotation") {
		t.Fatal("question edge")
	}
	again := PutAnnotation(failed, "provider_error", nil)
	if countID(again, "q-annotation") != 1 || !strings.HasPrefix(nodeByID(t, again, "q-annotation").Summary, "provider_error") {
		t.Fatal("duplicated question")
	}
	if countID(DropAnnotation(again), "q-annotation") != 0 {
		t.Fatal("annotation stayed")
	}
	long := strings.Repeat("ą", 90)
	titled, err := Merge(base, Note{Change: &NoteText{ID: "ch", Summary: long}})
	if err != nil {
		t.Fatal(err)
	}
	if len([]rune(nodeByID(t, titled, "ch").Title)) != 80 {
		t.Fatal(nodeByID(t, titled, "ch").Title)
	}
}

func nodeByID(t *testing.T, g review.Graph, id string) review.Node {
	t.Helper()
	for _, n := range g.Nodes {
		if string(n.ID) == id {
			return n
		}
	}
	t.Fatalf("missing %s", id)
	return review.Node{}
}

func hasEdge(g review.Graph, from, rel, to string) bool {
	for _, e := range g.Edges {
		if string(e.FromID) == from && e.Relation == review.Relation(rel) && string(e.ToID) == to {
			return true
		}
	}
	return false
}

func countID(g review.Graph, id string) int {
	n := 0
	for _, node := range g.Nodes {
		if string(node.ID) == id {
			n++
		}
	}
	return n
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/walk -count=1 -run TestMerge`

Expected: FAIL with `undefined: Merge`

- [ ] **Step 3: Write minimal implementation**

Append to `internal/walk/annotate.go`:

```go
// Merge copies summaries onto existing nodes and appends risks and questions.
// A colliding id returns an error and the caller keeps the previous graph.
func Merge(g review.Graph, note Note) (review.Graph, error) {
	out := cloneGraph(g)
	ids := map[review.NodeID]int{}
	for i, n := range out.Nodes {
		ids[n.ID] = i
	}
	if note.Change != nil {
		applySummary(&out, ids, "ch", note.Change.Summary, "interpretation")
	}
	for _, file := range note.Files {
		applySummary(&out, ids, review.NodeID(file.ID), file.Summary, file.Status)
	}
	for _, risk := range note.Risks {
		if err := appendLink(&out, ids, risk, review.NodeTypeRisk, "supports", true); err != nil {
			return g, err
		}
	}
	for _, q := range note.Questions {
		if err := appendLink(&out, ids, q, review.NodeTypeQuestion, "raises_question", false); err != nil {
			return g, err
		}
	}
	if diags := review.ValidateStructure(out); len(diags) != 0 {
		return g, fmt.Errorf("%s", diags[0].Code)
	}
	return out, nil
}

func applySummary(g *review.Graph, ids map[review.NodeID]int, id review.NodeID, summary, status string) {
	i, ok := ids[id]
	if !ok {
		return
	}
	g.Nodes[i].Summary = summary
	g.Nodes[i].Provenance.AuthorKind = review.AuthorAgent
	g.Nodes[i].Provenance.AuthorID = "openrouter"
	g.Nodes[i].Provenance.Status = mapStatus(status)
	if id == "ch" {
		g.Nodes[i].Title = firstLine(summary, 80)
	}
}

func appendLink(g *review.Graph, ids map[review.NodeID]int, link NoteRisk, kind review.NodeType, rel string, fromLink bool) error {
	id := review.NodeID(link.ID)
	if _, exists := ids[id]; exists {
		return fmt.Errorf("collision %s", id)
	}
	target := review.NodeID(link.TargetID)
	if _, ok := ids[target]; !ok {
		return fmt.Errorf("missing %s", target)
	}
	prov := g.Nodes[ids[target]].Provenance
	prov.AuthorKind = review.AuthorAgent
	prov.AuthorID = "openrouter"
	prov.Status = mapStatus(link.Status)
	g.Nodes = append(g.Nodes, review.Node{
		ID: id, Type: kind, Title: link.Title, Summary: link.Summary, Provenance: prov,
	})
	ids[id] = len(g.Nodes) - 1
	from, to := id, target
	if !fromLink {
		from, to = target, id
	}
	g.Edges = append(g.Edges, review.Edge{
		ID:         review.EdgeID("edge-" + string(from) + "-" + rel + "-" + string(to)),
		FromID:     from,
		Relation:   review.Relation(rel),
		ToID:       to,
		Provenance: prov,
	})
	return nil
}

func mapStatus(status string) review.ProvenanceStatus {
	if status == "interpretation" {
		return review.StatusInterpretation
	}
	return review.StatusHypothesis
}

func firstLine(summary string, n int) string {
	line, _, _ := strings.Cut(summary, "\n")
	runes := []rune(line)
	if len(runes) > n {
		return string(runes[:n])
	}
	return line
}

// PutAnnotation replaces q-annotation with one failure note.
func PutAnnotation(g review.Graph, code string, fileIDs []string) review.Graph {
	out := DropAnnotation(g)
	prov := out.Nodes[0].Provenance
	prov.AuthorKind = review.AuthorTool
	prov.AuthorID = "index"
	prov.Status = review.StatusUnknown
	summary := code
	if len(fileIDs) > 0 {
		summary += " " + strings.Join(fileIDs, " ")
	}
	out.Nodes = append(out.Nodes, review.Node{
		ID: "q-annotation", Type: review.NodeTypeQuestion, Title: code, Summary: summary, Provenance: prov,
	})
	out.Edges = append(out.Edges, review.Edge{
		ID: "edge-ch-raises_question-q-annotation", FromID: "ch", Relation: "raises_question", ToID: "q-annotation", Provenance: prov,
	})
	return out
}

// DropAnnotation removes q-annotation and edges that touch it.
func DropAnnotation(g review.Graph) review.Graph {
	out := cloneGraph(g)
	nodes := out.Nodes[:0]
	for _, n := range out.Nodes {
		if n.ID != "q-annotation" {
			nodes = append(nodes, n)
		}
	}
	out.Nodes = nodes
	edges := out.Edges[:0]
	for _, e := range out.Edges {
		if e.FromID != "q-annotation" && e.ToID != "q-annotation" {
			edges = append(edges, e)
		}
	}
	out.Edges = edges
	return out
}

func cloneGraph(g review.Graph) review.Graph {
	out := g
	out.Nodes = append([]review.Node(nil), g.Nodes...)
	out.Edges = append([]review.Edge(nil), g.Edges...)
	out.Assessments = append([]review.Assessment(nil), g.Assessments...)
	return out
}
```

`applySummary` ignores an unknown file id. `ParseBatch` already rejects unknown file ids, so `Merge` does not see them. A risk id that matches `f1` is a collision and returns the original graph to the caller only if the caller checks the error. `Merge` returns `g` on that error. The test covers it.

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/walk -count=1 -run TestMerge`

Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/walk/annotate.go internal/walk/merge_test.go
git commit -m "$(cat <<'EOF'
Merge a validated model note onto the base graph.

EOF
)"
```

---

### Task 4: Annotate through the price gate

**Files:**
- Create: `internal/walk/price.go`
- Modify: `internal/walk/annotate.go`
- Test: `internal/walk/price_test.go`
- Test: `internal/walk/annotate_run_test.go`

**Interfaces:**
- Consumes: `BuildPackets`, `ParseBatch`, `Merge`, `PutAnnotation`, `DropAnnotation`, `analysis.ModelClient`, `analysis.ModelGate`, `analysis.RetryPolicy`
- Produces:
  ```go
  type CeilingSource struct {
      Model        string
      LimitMicros  int64
      OutputTokens int
      InputChars   int
      Now          time.Time
  }
  func (CeilingSource) Quote(ctx context.Context, req analysis.Request) (analysis.PriceQuote, error)
  func Annotate(ctx context.Context, client analysis.ModelClient, model string, g review.Graph, files []Indexed, ids map[string]string, maxTokens int) (review.Graph, string, error)
  ```
  `model` is copied onto every `analysis.Request`. The gate refuses a request with an empty model. `Annotate` returns a non-nil error only when `ctx` is cancelled. The string is `ok` or the `q-annotation` summary. The returned graph already contains that node when the string is not `ok`.

- [ ] **Step 1: Write the failing test**

Create `internal/walk/price_test.go`:

```go
package walk

import (
	"context"
	"testing"
	"time"

	"github.com/jedrz/changegraph/internal/analysis"
)

func TestCeilingQuote(t *testing.T) {
	now := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	src := CeilingSource{Model: "model-a", LimitMicros: 1500, OutputTokens: 2000, InputChars: 40, Now: now}
	q, err := src.Quote(context.Background(), analysis.Request{Model: "model-a", MaxTokens: 2000})
	if err != nil {
		t.Fatal(err)
	}
	if q.PricingVersion == "" || q.UpperCostMicros != 1500 || q.OutputCeiling != 2000 || q.InputCeiling != 40 {
		t.Fatalf("quote %+v", q)
	}
	if !q.ValidUntil.After(now) || len(q.ProviderScope) != 1 || q.ProviderScope[0] != "model-a" {
		t.Fatalf("scope %+v", q)
	}
	if _, err := (CeilingSource{LimitMicros: 0, OutputTokens: 2000, Model: "model-a", Now: now}).Quote(context.Background(), analysis.Request{Model: "model-a", MaxTokens: 20}); err == nil {
		t.Fatal("zero budget quoted")
	}
}

type onceClient struct{ calls int }

func (c *onceClient) Analyze(ctx context.Context, req analysis.Request) (analysis.Response, error) {
	c.calls++
	return analysis.Response{FinishReason: "stop", Content: `{"schemaVersion":"1.0","change":{"id":"ch","summary":"paid"},"files":[{"id":"f1","summary":"touched","status":"hypothesis"}]}`}, nil
}

type ledger struct{}

func (ledger) Reserve(ctx context.Context, req analysis.ReservationRequest) (analysis.Reservation, error) {
	return analysis.Reservation{BudgetID: req.BudgetID, AnalysisID: req.AnalysisID, AttemptID: req.AttemptID, AmountMicros: req.AmountMicros}, nil
}
func (ledger) Settle(ctx context.Context, s analysis.Settlement) error { return nil }

func TestGateCallsOnce(t *testing.T) {
	inner := &onceClient{}
	src := CeilingSource{Model: "model-a", LimitMicros: 100, OutputTokens: 20, InputChars: 8, Now: time.Now().Add(time.Minute)}
	gate := analysis.NewModelGate(inner, ledger{}, src, analysis.DefaultOutgoingPolicy()).(*analysis.ModelGate)
	gate.LimitMicros = 100
	_, err := gate.Analyze(context.Background(), analysis.Request{
		AnalysisID: "an", AttemptID: "a1", Model: "model-a", MaxTokens: 20,
		Messages: []analysis.Message{{Role: "user", Content: "facts"}},
	})
	if err != nil || inner.calls != 1 {
		t.Fatalf("calls %d err %v", inner.calls, err)
	}
}
```

Create `internal/walk/annotate_run_test.go`:

```go
package walk

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jedrz/changegraph/internal/analysis"
	"github.com/jedrz/changegraph/internal/review"
)

type scriptClient struct {
	bodies []string
	err    error
}

func (s *scriptClient) Analyze(ctx context.Context, req analysis.Request) (analysis.Response, error) {
	if s.err != nil {
		return analysis.Response{}, s.err
	}
	body := s.bodies[0]
	s.bodies = s.bodies[1:]
	return analysis.Response{FinishReason: "stop", Content: body}, nil
}

func TestAnnotate(t *testing.T) {
	snap := review.SnapshotRef{RepoID: "repo", BaseSHA: "aaa", HeadSHA: "bbb"}
	files := []Indexed{{Path: "A.java", After: &SideText{Hash: "h", Text: "class A {}"}}}
	g := BaseGraph(snap, files)
	ids := map[string]string{"A.java": "f1"}
	okClient := &scriptClient{bodies: []string{`{"schemaVersion":"1.0","change":{"id":"ch","summary":"adds A"},"files":[{"id":"f1","summary":"new type","status":"interpretation"}]}`}}
	got, status, err := Annotate(context.Background(), okClient, "model-a", g, files, ids, 200)
	if err != nil || status != "ok" || nodeSummary(got, "ch") != "adds A" {
		t.Fatalf("status %s err %v summary %q", status, err, nodeSummary(got, "ch"))
	}
	if nodeSummary(got, "q-annotation") != "" {
		t.Fatal("failure node on success")
	}
	bad := &scriptClient{err: errors.New("openrouter api key and model are not configured")}
	failed, status, err := Annotate(context.Background(), bad, "model-a", g, files, ids, 200)
	if err != nil || !strings.HasPrefix(status, "unconfigured") || nodeSummary(failed, "q-annotation") == "" {
		t.Fatalf("unconfigured status %s err %v", status, err)
	}
	priced := &scriptClient{err: analysis.ErrPricingUnavailable}
	failed, status, err = Annotate(context.Background(), priced, "model-a", g, files, ids, 200)
	if err != nil || !strings.HasPrefix(status, "pricing_unavailable") {
		t.Fatalf("pricing %s", status)
	}
	rejected := &scriptClient{bodies: []string{`{"schemaVersion":"1.0","files":[{"id":"nope","summary":"x","status":"interpretation"}]}`}}
	failed, status, err = Annotate(context.Background(), rejected, "model-a", g, files, ids, 200)
	if err != nil || !strings.HasPrefix(status, "batch_rejected") || !strings.Contains(status, "f1") {
		t.Fatalf("batch %s", status)
	}
	if nodeSummary(failed, "f1") != "" {
		t.Fatal("rejected batch wrote a summary")
	}
}

func nodeSummary(g review.Graph, id string) string {
	for _, n := range g.Nodes {
		if string(n.ID) == id {
			return n.Summary
		}
	}
	return ""
}
```

Check `analysis.BudgetLedger` while writing the fake. If `Settle` or `Reserve` has extra methods, add them to `ledger` until this test compiles. Do not change `analysis`.

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/walk -count=1 -run 'TestCeilingQuote|TestGateCallsOnce|TestAnnotate'`

Expected: FAIL with `undefined: CeilingSource`

- [ ] **Step 3: Write minimal implementation**

Create `internal/walk/price.go`:

```go
package walk

import (
	"context"
	"fmt"
	"time"

	"github.com/jedrz/changegraph/internal/analysis"
)

// CeilingSource prices one annotation call at the configured micro-USD ceiling.
// A zero ceiling refuses before HTTP.
type CeilingSource struct {
	Model        string
	LimitMicros  int64
	OutputTokens int
	InputChars   int
	Now          time.Time
}

// Quote returns the hard cap for this model. LimitMicros must be positive.
func (s CeilingSource) Quote(ctx context.Context, req analysis.Request) (analysis.PriceQuote, error) {
	if err := ctx.Err(); err != nil {
		return analysis.PriceQuote{}, err
	}
	if s.LimitMicros <= 0 || s.OutputTokens <= 0 || s.Model == "" {
		return analysis.PriceQuote{}, analysis.ErrPricingUnavailable
	}
	in := s.InputChars
	if in <= 0 {
		in = 1
	}
	now := s.Now
	if now.IsZero() {
		now = time.Now()
	}
	return analysis.PriceQuote{
		PricingVersion:  "ceiling-1",
		Model:           s.Model,
		ProviderScope:   []string{s.Model},
		ValidUntil:      now.Add(time.Minute),
		InputCeiling:    in,
		OutputCeiling:   s.OutputTokens,
		UpperCostMicros: s.LimitMicros,
	}, nil
}

// AnnotationTokens is 2000 unless the caller already read CHANGEGRAPH_MODEL_MAX_TOKENS.
func AnnotationTokens(fromEnv int, envSet bool) int {
	if envSet {
		return fromEnv
	}
	return 2000
}
```

Append `Annotate` to `internal/walk/annotate.go`:

```go
// Annotate sends each packet through client and merges accepted notes.
// The error is only context cancellation. status is ok or the q-annotation summary.
func Annotate(ctx context.Context, client analysis.ModelClient, model string, g review.Graph, files []Indexed, ids map[string]string, maxTokens int) (review.Graph, string, error) {
	if len(files) == 0 {
		return DropAnnotation(g), "ok", nil
	}
	packets := BuildPackets(files, ids)
	var failed []string
	code := ""
	policy := analysis.DefaultRetryPolicy()
	for _, packet := range packets {
		if err := ctx.Err(); err != nil {
			return finish(g, code, failed), "", err
		}
		raw, err := policy.Execute(ctx, client, analysis.Request{
			AnalysisID: "annotation",
			Model:      model,
			MaxTokens:  maxTokens,
			Messages:   []analysis.Message{{Role: "user", Content: packetJSON(packet)}},
		}, func(content string) error {
			_, parseErr := ParseBatch(content, packet)
			return parseErr
		})
		if err != nil {
			if ctx.Err() != nil {
				return finish(g, code, failed), "", err
			}
			code = failureCode(err, code)
			failed = append(failed, packetIDs(packet)...)
			continue
		}
		note, err := ParseBatch(raw.Response.Content, packet)
		if err != nil {
			code = firstCode(code, "batch_rejected")
			failed = append(failed, packetIDs(packet)...)
			continue
		}
		next, err := Merge(g, note)
		if err != nil {
			code = firstCode(code, "batch_rejected")
			failed = append(failed, packetIDs(packet)...)
			continue
		}
		g = next
	}
	g, status := finish(g, code, failed)
	return g, status, nil
}

func finish(g review.Graph, code string, failed []string) (review.Graph, string) {
	if code == "" {
		return DropAnnotation(g), "ok"
	}
	g = PutAnnotation(g, code, failed)
	for _, n := range g.Nodes {
		if n.ID == "q-annotation" {
			return g, n.Summary
		}
	}
	return g, code
}

func failureCode(err error, current string) string {
	if errors.Is(err, analysis.ErrPricingUnavailable) {
		return firstCode(current, "pricing_unavailable")
	}
	if strings.Contains(err.Error(), "not configured") {
		return firstCode(current, "unconfigured")
	}
	return firstCode(current, "provider_error")
}

func firstCode(current, next string) string {
	if current == "" {
		return next
	}
	return current
}

func packetIDs(packet Batch) []string {
	out := make([]string, len(packet.Files))
	for i, file := range packet.Files {
		out[i] = file.ID
	}
	return out
}

func packetJSON(packet Batch) string {
	raw, err := json.Marshal(struct {
		ChangeID string      `json:"changeId"`
		Files    []BatchFile `json:"files"`
	}{ChangeID: "ch", Files: packet.Files})
	if err != nil {
		return "{}"
	}
	return string(raw)
}
```

Add `"errors"` to the import list of `annotate.go`. `analysis` is already imported by the new function's file, so add that import too.

`RetryPolicy.Execute` sets `AttemptID` itself when empty. Leave `Model` empty here; Task 5 sets it on the request by wrapping the client. The gate test does not use `Annotate`.

If `Execute` returns `Complete: false` with a nil error, treat that as `provider_error`. Add that check before `ParseBatch`.

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/walk -count=1 -run 'TestCeilingQuote|TestGateCallsOnce|TestAnnotate|TestMerge|TestPacketsAndParse'`

Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/walk/price.go internal/walk/price_test.go internal/walk/annotate.go internal/walk/annotate_run_test.go
git commit -m "$(cat <<'EOF'
Annotate the base graph through a capped model call.

EOF
)"
```

---

### Task 5: Store the graph from agent and tui

**Files:**
- Modify: `cmd/changegraph/author_cgo.go`
- Modify: `cmd/changegraph/author_nocgo.go`
- Modify: `cmd/changegraph/review.go`
- Modify: `cmd/changegraph/app.go`
- Modify: `cmd/changegraph/author_test.go`
- Test: `internal/walk/install_test.go`

**Interfaces:**
- Consumes: `BaseGraph`, `Annotate`, `AnnotationTokens`, `CeilingSource`, `analysis.ModelClient`, `engine.ApplyAuthoredGraph`
- Produces: `authorResult` JSON fields `base`, `head`, `nodes`, `files`, `annotation`, `version`. `authorReview` takes the model client:
  ```go
  func authorReview(ctx context.Context, repo, stateDir, sessionID, base, head string, client analysis.ModelClient, maxTokens int) (authorResult, error)
  ```

- [ ] **Step 1: Write the failing test**

Create `internal/walk/install_test.go`:

```go
package walk

import (
	"context"
	"testing"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
)

func TestInstallKeepsDecision(t *testing.T) {
	ctx := context.Background()
	store := engine.NewMemoryStore()
	svc := engine.NewSessionService(store, nil)
	snap := review.SnapshotRef{RepoID: "repo", BaseSHA: "aaa", HeadSHA: "bbb"}
	sess, err := svc.CreateSession(ctx, engine.CreateSessionCommand{CommandID: "create-walk", Snapshot: snap})
	if err != nil {
		t.Fatal(err)
	}
	g := BaseGraph(snap, []Indexed{{Path: "A.java", After: &SideText{Hash: "h"}}})
	if err := Install(ctx, svc, sess.ID, g); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RecordDecision(ctx, engine.DecisionCommand{
		CommandID: "dec-1", SessionID: sess.ID, NodeID: "ch",
		Status: engine.DecisionHumanReview, ExpectedVersion: 2, Snapshot: snap,
	}, engine.Actor{Kind: review.AuthorHuman, ID: "human"}); err != nil {
		t.Fatal(err)
	}
	next := BaseGraph(snap, []Indexed{{Path: "A.java", After: &SideText{Hash: "h2"}}})
	if err := Install(ctx, svc, sess.ID, next); err != nil {
		t.Fatal(err)
	}
	agg, err := store.Load(ctx, sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(agg.Decisions) != 1 || agg.Decisions[0].Status != engine.DecisionHumanReview {
		t.Fatalf("decisions %+v", agg.Decisions)
	}
	if agg.Graph.Nodes[1].After.ContentHash != "h2" {
		t.Fatalf("graph %+v", agg.Graph.Nodes[1])
	}
}
```

`ExpectedVersion: 2` matches create version 1 plus the first install. If `CreateSession` or `ApplyAuthoredGraph` uses another version, read the loaded version after the first `Install` and pass that as `ExpectedVersion`. Do not skip the decision assertion.

Add this assertion to `cmd/changegraph/author_test.go` inside `TestAuthorReviewInstallsGraph` after `authorReview` returns. The call gains two arguments, so update the call in the same step as the implementation. The new assertion:

```go
	if got.Files != 1 || got.Annotation == "" || got.Base == "" || got.Head == "" {
		t.Fatalf("result %+v", got)
	}
	var question int
	for _, n := range agg.Graph.Nodes {
		if n.Type == review.NodeTypeArchitecture {
			t.Fatal("architecture node")
		}
		if n.ID == "q-annotation" {
			question++
		}
		if n.ID == "f1" && (n.Before == nil || n.After == nil) {
			t.Fatal("sample file lost a side")
		}
	}
	if question != 1 {
		t.Fatalf("annotation nodes %d result %+v", question, got)
	}
```

The sample repo has no OpenRouter env in the test, so `annotation` starts with `unconfigured` and the command still returns nil error.

Add `TestAuthorReviewNoJava` in `author_test.go`: a git repo whose only commit is `README.md`. `authorReview` returns nil error, `Files == 0`, `Annotation == "ok"`, and the stored graph has one `change` node and no `q-annotation`.

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/walk -count=1 -run TestInstallKeepsDecision`

Expected: FAIL with `undefined: Install`

- [ ] **Step 3: Write minimal implementation**

Append to `internal/walk/annotate.go`:

```go
// Install stores graph and leaves decisions already on the aggregate in place.
// CommandID includes a content hash so a second install of the same SHA is a new command.
func Install(ctx context.Context, svc *engine.Service, id engine.SessionID, g review.Graph) error {
	_, err := svc.ApplyAuthoredGraph(ctx, engine.ApplyAuthoredGraphCommand{
		CommandID: "walk-" + graphDigest(g),
		SessionID: id,
		Snapshot:  g.Snapshot,
		Graph:     g,
	})
	return err
}

func graphDigest(g review.Graph) string {
	var b strings.Builder
	for _, n := range g.Nodes {
		fmt.Fprintf(&b, "%s %s %s ", n.ID, n.Summary, n.Title)
		if n.Before != nil {
			b.WriteString(n.Before.ContentHash)
		}
		if n.After != nil {
			b.WriteString(n.After.ContentHash)
		}
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:8])
}
```

Add the `engine`, `crypto/sha256`, `encoding/hex`, and `strings` imports. `fmt` is already imported.

Replace the body of `authorReview` after a successful `indexSnapshot`. Call `indexedFiles` below. `BaseGraph` sorts the same way, so `f1` matches in both.

Call `walk.Install` with the base graph before `Annotate`. Then:

```go
	annotated, status, annErr := walk.Annotate(ctx, client, model, graph, indexed, ids, maxTokens)
	if annErr != nil && ctx.Err() == nil {
		return authorResult{}, annErr
	}
	if err := walk.Install(ctx, engine.NewSessionService(store, nil), engine.SessionID(sessionID), annotated); err != nil {
		return authorResult{}, err
	}
```

On `ctx.Err()` after the base install, still `Install` the graph `Annotate` returned and return a nil error. The base graph is already stored.

Delete the `writeReviewCGL`, `cgl.Parse`, `cgl.Compile`, `groundChange`, and `agent.VerifyAuthorGraph` calls from this function. Leave those functions in the file if other tests call them. Do not use them for `agent` or `tui`.

Zero Java files: when the catalog is nil or `Files()` is empty, `indexed` is nil. Still build `BaseGraph` from the report SHAs and repo id. Do not return the `INDEX` / `no .java files` error.

`authorResult` becomes:

```go
type authorResult struct {
	Base       string `json:"base"`
	Head       string `json:"head"`
	Nodes      int    `json:"nodes"`
	Files      int    `json:"files"`
	Annotation string `json:"annotation"`
	Version    int64  `json:"version"`
}
```

`runTUI` and `runAgent` call `modelClient`. When `modelClient` returns a client, pass it. Token count:

```go
	_, model, tokens, err := modelClient(ledger)
	envSet := os.Getenv(envMaxTokens) != ""
	tokens = walk.AnnotationTokens(tokens, envSet)
```

Wrap the client so each packet is quoted at its own length:

```go
type packetGate struct {
	inner   analysis.ModelClient
	ledger  analysis.BudgetLedger
	model   string
	limit   int64
	tokens  int
}

func (p packetGate) Analyze(ctx context.Context, req analysis.Request) (analysis.Response, error) {
	chars := 1
	if len(req.Messages) > 0 {
		chars = len(req.Messages[0].Content)
	}
	src := walk.CeilingSource{Model: p.model, LimitMicros: p.limit, OutputTokens: p.tokens, InputChars: chars, Now: time.Now()}
	gate := analysis.NewModelGate(p.inner, p.ledger, src, analysis.DefaultOutgoingPolicy()).(*analysis.ModelGate)
	gate.LimitMicros = p.limit
	req.Model = p.model
	req.MaxTokens = p.tokens
	return gate.Analyze(ctx, req)
}
```

Pass `packetGate` into `authorReview` as the `analysis.ModelClient`. `Annotate` still sets `Model` and `MaxTokens` on the request; the wrapper overwrites them with the configured values before the gate sees them. `InputChars` is the length of that packet JSON.

Map the catalog with this function in `author_cgo.go`:

```go
func indexedFiles(cat *java.Catalog) ([]walk.Indexed, map[string]string) {
	if cat == nil {
		return nil, map[string]string{}
	}
	byPath := map[string]*walk.Indexed{}
	var paths []string
	for _, file := range cat.Files() {
		item := byPath[file.Path]
		if item == nil {
			item = &walk.Indexed{Path: file.Path}
			byPath[file.Path] = item
			paths = append(paths, file.Path)
		}
		side := &walk.SideText{Hash: file.ContentHash, Text: string(file.Bytes)}
		if file.Side == review.SideBase {
			item.Before = side
		} else {
			item.After = side
		}
	}
	names := map[string][]string{}
	for _, sym := range cat.Symbols() {
		if sym.Name == "" {
			continue
		}
		names[sym.Path] = append(names[sym.Path], sym.Name)
	}
	sort.Strings(paths)
	out := make([]walk.Indexed, 0, len(paths))
	ids := map[string]string{}
	for i, path := range paths {
		item := *byPath[path]
		item.Symbols = names[path]
		out = append(out, item)
		ids[path] = fmt.Sprintf("f%d", i+1)
	}
	return out, ids
}
```

`BaseGraph` sorts again. The ids passed to `Annotate` use the same sort, so `f1` is the first path in both. Zero files returns a nil slice and an empty id map.

`author_nocgo.go` keeps the same signature and still returns the existing unavailable error before doing work.

Update `TestAuthorReviewInstallsGraph` to the new signature and the assertions from Step 1. Add `TestAuthorReviewNoJava`.

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/walk -count=1 -run TestInstallKeepsDecision`

Expected: PASS

Run: `go test -tags cgo ./cmd/changegraph -count=1 -run 'TestAuthorReviewInstallsGraph|TestAuthorReviewNoJava'`

Expected: PASS. If this module builds `author_cgo.go` without an extra tag, drop `-tags cgo`.

- [ ] **Step 5: Commit**

```bash
git add internal/walk/annotate.go internal/walk/install_test.go cmd/changegraph/author_cgo.go cmd/changegraph/author_nocgo.go cmd/changegraph/author_test.go cmd/changegraph/review.go cmd/changegraph/app.go
git commit -m "$(cat <<'EOF'
Store the indexed graph and its annotation on the session.

EOF
)"
```

---

### Task 6: Blobs checked against the source hash

**Files:**
- Create: `internal/walk/load.go`
- Test: `internal/walk/load_test.go`

**Interfaces:**
- Consumes: `review.Graph`, a reader `Read(ctx, side, path) ([]byte, error)`
- Produces:
  ```go
  type Blob struct {
      Before string
      After  string
      Err    string
  }
  func LoadBlobs(ctx context.Context, g review.Graph, read func(ctx context.Context, side review.Side, path string) ([]byte, error)) (map[string]Blob, error)
  ```
  The map key is the behavior node id. `Err` is set when sha256 of the bytes is not the `ContentHash`. A missing side returns `source.ErrNotFound` from `read` and becomes an empty string, not `Err`.

- [ ] **Step 1: Write the failing test**

```go
package walk

import (
	"context"
	"errors"
	"testing"

	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
)

func TestLoadBlobs(t *testing.T) {
	snap := review.SnapshotRef{RepoID: "repo", BaseSHA: "aaa", HeadSHA: "bbb"}
	before := "class A {}"
	after := "class A { int x; }"
	g := BaseGraph(snap, []Indexed{{Path: "A.java", Before: &SideText{Hash: sha(before), Text: before}, After: &SideText{Hash: sha(after), Text: after}}})
	blobs, err := LoadBlobs(context.Background(), g, func(ctx context.Context, side review.Side, path string) ([]byte, error) {
		if side == review.SideBase {
			return []byte(before), nil
		}
		return []byte(after), nil
	})
	if err != nil || blobs["f1"].Before != before || blobs["f1"].After != after || blobs["f1"].Err != "" {
		t.Fatalf("blobs %+v err %v", blobs["f1"], err)
	}
	bad, err := LoadBlobs(context.Background(), g, func(ctx context.Context, side review.Side, path string) ([]byte, error) {
		return []byte("other"), nil
	})
	if err != nil || bad["f1"].Err == "" || bad["f1"].Before != "" {
		t.Fatalf("bad %+v", bad["f1"])
	}
	missing, err := LoadBlobs(context.Background(), g, func(ctx context.Context, side review.Side, path string) ([]byte, error) {
		if side == review.SideBase {
			return nil, source.ErrNotFound
		}
		return []byte(after), nil
	})
	if err != nil || missing["f1"].Err != "" || missing["f1"].Before != "" || missing["f1"].After != after {
		t.Fatalf("missing %+v err %v", missing["f1"], err)
	}
}

func sha(s string) string {
	sum := sha256Sum([]byte(s))
	return sum
}
```

`sha256Sum` is implemented in `load.go` and is the hex sha256, the same encoding as `review.SourceRef.ContentHash` produced by the index.

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/walk -count=1 -run TestLoadBlobs`

Expected: FAIL with `undefined: LoadBlobs`

- [ ] **Step 3: Write minimal implementation**

```go
package walk

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"

	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
)

// Blob is the text of one behavior node. Err is a hash mismatch.
type Blob struct {
	Before string
	After  string
	Err    string
}

// LoadBlobs reads both sides. ErrNotFound is an empty side. Any other read error is returned.
func LoadBlobs(ctx context.Context, g review.Graph, read func(ctx context.Context, side review.Side, path string) ([]byte, error)) (map[string]Blob, error) {
	out := map[string]Blob{}
	for _, n := range g.Nodes {
		if n.Type != review.NodeTypeBehavior {
			continue
		}
		var blob Blob
		var mismatch bool
		text, bad, err := readSide(ctx, read, n.Before)
		if err != nil {
			return nil, err
		}
		blob.Before = text
		mismatch = mismatch || bad
		text, bad, err = readSide(ctx, read, n.After)
		if err != nil {
			return nil, err
		}
		blob.After = text
		if mismatch || bad {
			blob = Blob{Err: "hash mismatch"}
		}
		out[string(n.ID)] = blob
	}
	return out, nil
}

func readSide(ctx context.Context, read func(context.Context, review.Side, string) ([]byte, error), ref *review.SourceRef) (string, bool, error) {
	if ref == nil {
		return "", false, nil
	}
	body, err := read(ctx, ref.Side, ref.Path)
	if errors.Is(err, source.ErrNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if sha256Sum(body) != ref.ContentHash {
		return "", true, nil
	}
	return string(body), false, nil
}

func sha256Sum(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}
```

The test helper calls `sha256Sum`. It is in the same package.

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/walk -count=1 -run TestLoadBlobs`

Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/walk/load.go internal/walk/load_test.go
git commit -m "$(cat <<'EOF'
Read review blobs only when the content hash matches.

EOF
)"
```

---

### Task 7: Deck projection

**Files:**
- Modify: `internal/walk/diff.go`
- Create: `internal/walk/deck.go`
- Test: `internal/walk/deck_test.go`

**Interfaces:**
- Consumes: `review.Graph`, `Blob`
- Produces:
  ```go
  type CardKind string
  const (
      CardSummary  CardKind = "summary"
      CardRisk     CardKind = "risk"
      CardQuestion CardKind = "question"
      CardHunk     CardKind = "hunk"
      CardDecision CardKind = "decision"
      CardError    CardKind = "error"
  )
  type Card struct {
      Kind       CardKind
      NodeID     string
      Title      string
      Body       string
      Path       string
      Hunk       int
      SourceLine int
      Cont       bool
      Diff, Base, Head string
  }
  type Anchor struct {
      Kind, NodeID, Path string
      Hunk, Line         int
  }
  func Deck(g review.Graph, blobs map[string]Blob, width, height int) []Card
  func Find(cards []Card, anchor Anchor) int
  ```
  `CardKind` values: `summary`, `risk`, `question`, `hunk`, `decision`, `error`.

- [ ] **Step 1: Write the failing test**

```go
package walk

import (
	"strings"
	"testing"

	"github.com/jedrz/changegraph/internal/review"
)

func TestDeck(t *testing.T) {
	snap := review.SnapshotRef{RepoID: "repo", BaseSHA: "aaa", HeadSHA: "bbb"}
	before := "a\nb\nc\n"
	after := "a\nB\nc\n"
	g := BaseGraph(snap, []Indexed{{Path: "A.java", Before: &SideText{Hash: "0", Text: before}, After: &SideText{Hash: "1", Text: after}}})
	g.Nodes[0].Summary = "adds a field"
	g.Nodes[1].Summary = "field B\nmore"
	g.Nodes = append(g.Nodes, review.Node{ID: "r1", Type: review.NodeTypeRisk, Title: "race", Summary: "map"})
	g.Edges = append(g.Edges, review.Edge{FromID: "r1", Relation: "supports", ToID: "f1"})
	cards := Deck(g, map[string]Blob{"f1": {Before: before, After: after}}, 40, 12)
	if cards[0].Kind != "summary" || !strings.Contains(cards[0].Body, "adds a field") {
		t.Fatalf("first %+v", cards[0])
	}
	if cards[1].Kind != "risk" || cards[len(cards)-1].Kind != "decision" || cards[len(cards)-1].NodeID != "ch" {
		t.Fatalf("ends %+v %+v", cards[1], cards[len(cards)-1])
	}
	var hunk Card
	for _, c := range cards {
		if c.Kind == "hunk" && strings.Contains(c.Diff, "B") {
			hunk = c
		}
	}
	if hunk.Path != "A.java" || !strings.Contains(hunk.Body, "field B") || !strings.Contains(hunk.Diff, "@@") {
		t.Fatalf("hunk %+v", hunk)
	}
	tall := strings.Repeat("same\n", 5) + "old\n" + strings.Repeat("same\n", 5)
	changed := strings.Repeat("same\n", 5) + "new\n" + strings.Repeat("same\n", 5)
	wide := BaseGraph(snap, []Indexed{{Path: "W.java", Before: &SideText{Hash: "a", Text: tall}, After: &SideText{Hash: "b", Text: changed}}})
	wide.Nodes[1].Summary = "wrap"
	parts := Deck(wide, map[string]Blob{"f1": {Before: tall, After: changed}}, 20, 8)
	var cont int
	for _, c := range parts {
		if c.Kind == "hunk" && c.Cont {
			cont++
			if !strings.Contains(c.Body, "ciąg dalszy") {
				t.Fatalf("cont %+v", c)
			}
		}
	}
	if cont == 0 {
		t.Fatal("tall hunk stayed one card")
	}
	none := Deck(BaseGraph(snap, nil), nil, 40, 12)
	if len(none) != 2 || none[0].Kind != "summary" || none[1].Kind != "decision" {
		t.Fatalf("empty %+v", none)
	}
	bad := Deck(g, map[string]Blob{"f1": {Err: "hash mismatch"}}, 40, 12)
	sawErr := false
	for _, c := range bad {
		if c.Kind == "error" && strings.Contains(c.Body, "hash mismatch") {
			sawErr = true
		}
	}
	if !sawErr {
		t.Fatal("hash error missing")
	}
	anchor := Anchor{Kind: "hunk", NodeID: "f1", Path: "A.java", Hunk: hunk.Hunk, Line: hunk.SourceLine}
	if Find(cards, anchor) < 0 {
		t.Fatal("anchor missed")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/walk -count=1 -run TestDeck`

Expected: FAIL with `undefined: Deck`

- [ ] **Step 3: Write minimal implementation**

Add `Unified` to `internal/walk/diff.go`. Identical inputs return `""`. A change emits a hunk header `@@ -old,count +new,count @@` and three lines of context.

```go
type editKind int

const (
	editEq editKind = iota
	editDel
	editIns
)

type edit struct {
	kind     editKind
	text     string
	old, new int
}

// Unified returns a context diff. The deck splits it on lines that start with @@.
func Unified(before, after string) string {
	if before == after {
		return ""
	}
	a := strings.Split(before, "\n")
	b := strings.Split(after, "\n")
	script := editScript(a, b)
	return formatHunks(script, 3)
}

func editScript(a, b []string) []edit {
	n, m := len(a), len(b)
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}
	var out []edit
	i, j := 0, 0
	oldN, newN := 1, 1
	for i < n && j < m {
		switch {
		case a[i] == b[j]:
			out = append(out, edit{editEq, a[i], oldN, newN})
			i, j, oldN, newN = i+1, j+1, oldN+1, newN+1
		case dp[i+1][j] >= dp[i][j+1]:
			out = append(out, edit{editDel, a[i], oldN, newN})
			i, oldN = i+1, oldN+1
		default:
			out = append(out, edit{editIns, b[j], oldN, newN})
			j, newN = j+1, newN+1
		}
	}
	for ; i < n; i, oldN = i+1, oldN+1 {
		out = append(out, edit{editDel, a[i], oldN, newN})
	}
	for ; j < m; j, newN = j+1, newN+1 {
		out = append(out, edit{editIns, b[j], oldN, newN})
	}
	return out
}

func formatHunks(script []edit, context int) string {
	var b strings.Builder
	for _, hunk := range groupHunks(script, context) {
		oldStart, newStart := hunk[0].old, hunk[0].new
		oldCount, newCount := 0, 0
		for _, e := range hunk {
			if e.kind != editIns {
				oldCount++
			}
			if e.kind != editDel {
				newCount++
			}
		}
		fmt.Fprintf(&b, "@@ -%d,%d +%d,%d @@\n", oldStart, oldCount, newStart, newCount)
		for _, e := range hunk {
			switch e.kind {
			case editEq:
				b.WriteString(" " + e.text + "\n")
			case editDel:
				b.WriteString("-" + e.text + "\n")
			case editIns:
				b.WriteString("+" + e.text + "\n")
			}
		}
	}
	return b.String()
}

func groupHunks(script []edit, context int) [][]edit {
	var changed []int
	for i, e := range script {
		if e.kind != editEq {
			changed = append(changed, i)
		}
	}
	if len(changed) == 0 {
		return nil
	}
	var groups [][]edit
	start := changed[0]
	end := changed[0]
	for _, idx := range changed[1:] {
		if idx-end > context*2 {
			groups = append(groups, sliceContext(script, start, end, context))
			start = idx
		}
		end = idx
	}
	groups = append(groups, sliceContext(script, start, end, context))
	return groups
}

func sliceContext(script []edit, start, end, context int) []edit {
	from := start - context
	if from < 0 {
		from = 0
	}
	to := end + context
	if to >= len(script) {
		to = len(script) - 1
	}
	return append([]edit(nil), script[from:to+1]...)
}
```

`diff.go` imports `fmt` and `strings`. `Deck` in `internal/walk/deck.go` follows the rules below. `Unified` is in this package.

1. Summary card from `ch`: title, summary, file count, both SHAs, provenance status. Split the body to `height-1` wrapped rows. Continuation cards keep `Kind == summary` and `NodeID == ch`.
2. Risk nodes sorted by id, then question nodes sorted by id. One series of cards each. Body is title plus summary.
3. Behavior nodes in node order, which is `f1`…`fN`. Blob `Err` produces one `error` card and no hunks. Empty unified diff produces one `hunk` card whose diff body is `brak diffa`. Otherwise split `Unified` on lines that start with `@@`.
4. Header for a hunk card is path, hunk number, the first line of the behavior summary or the path, and `ciąg dalszy` when `Cont` is true. At most those 4 lines. Remaining rows are the wrapped diff. Further rows are the next card with the same hunk number and `Cont` true. `SourceLine` is the old-file line of the first diff line on that card, parsed from the hunk header when the line is context or a deletion, otherwise the new-file line.
5. `Diff` holds the slice. `Base` holds the same slice with `+` lines removed. `Head` holds it with `-` lines removed. `Body` for a hunk card is the header plus `Diff`.
6. The last card is `Kind == decision`, `NodeID == ch`, title `Decyzja`.
7. `Find` returns the index of the card with the same kind, node, path, and hunk whose `SourceLine` is the greatest value still less than or equal to `anchor.Line`. Summary, risk, question, and decision match on kind and node id only.

Wrap at `width`. A wrapped visual row counts toward the body limit. Width below 1 is treated as 1. Height below 5 still yields cards; the body limit is at least 1 row.

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/walk -count=1 -run TestDeck`

Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/walk/diff.go internal/walk/deck.go internal/walk/deck_test.go
git commit -m "$(cat <<'EOF'
Project the review graph into full-screen cards.

EOF
)"
```

The unified diff implementation is code, not a description of a later pass. Put the full `Unified` function in `diff.go` in this step. A deck that only checks `strings.Contains(diff, "@@")` is not done until `Unified` emits that header from the `a/b/c` versus `a/B/c` fixture.

---

### Task 8: Deck screen

**Files:**
- Create: `internal/tui/deck.go`
- Test: `internal/tui/deck_test.go`

**Interfaces:**
- Consumes: `walk.Deck`, `walk.Find`, `walk.Card`, `OpenForm`
- Produces:
  ```go
  type DeckModel struct { /* unexported fields */ }
  func NewDeck(in DeckInput) DeckModel
  func (m DeckModel) Init() tea.Cmd
  func (m DeckModel) Update(msg tea.Msg) (tea.Model, tea.Cmd)
  func (m DeckModel) View() tea.View
  type DeckInput struct {
      SessionID engine.SessionID
      Graph     review.Graph
      Blobs     map[string]walk.Blob
      Form      FormInput
  }
  ```

- [ ] **Step 1: Write the failing test**

```go
package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/walk"
)

func TestDeckScreen(t *testing.T) {
	snap := review.SnapshotRef{RepoID: "repo", BaseSHA: "aaa", HeadSHA: "bbb"}
	g := walk.BaseGraph(snap, []walk.Indexed{{
		Path: "A.java",
		Before: &walk.SideText{Hash: "0"},
		After:  &walk.SideText{Hash: "1"},
	}})
	g.Nodes[0].Summary = "adds A"
	g.Nodes[1].Summary = "type A"
	blobs := map[string]walk.Blob{"f1": {Before: "class A {}", After: "class A { int x; }"}}
	m := NewDeck(DeckInput{
		SessionID: "sess", Graph: g, Blobs: blobs,
		Form: FormInput{Ctx: context.Background(), SessionID: "sess", ActorID: "human", Target: "ch", Snapshot: snap, Version: 2, Commands: deckCommands{}},
	})
	m = deckSize(t, m, 40, 16)
	body := deckText(m)
	if !strings.Contains(body, "adds A") {
		t.Fatalf("start %s", body)
	}
	m = deckKey(t, m, tea.KeyDown)
	if !strings.Contains(deckText(m), "A.java") {
		t.Fatalf("hunk %s", deckText(m))
	}
	scrolled := deckText(m)
	m = deckKey(t, m, tea.KeyDown)
	if deckText(m) == scrolled && strings.Contains(scrolled, "class A") {
		t.Fatal("down scrolled the diff")
	}
	m = deckKey(t, m, 'v')
	if strings.Contains(deckText(m), "+++") || strings.Contains(deckText(m), "-class") {
		t.Fatalf("v left the diff mode on a non-hunk or failed to switch: %s", deckText(m))
	}
	m = NewDeck(DeckInput{SessionID: "sess", Graph: g, Blobs: blobs, Form: FormInput{Ctx: context.Background(), SessionID: "sess", ActorID: "human", Target: "ch", Snapshot: snap, Version: 2, Commands: deckCommands{}}})
	m = deckSize(t, m, 40, 16)
	before := deckText(m)
	m = deckKey(t, m, 'v')
	if deckText(m) != before {
		t.Fatal("v changed the summary")
	}
	m = deckKey(t, m, 'r')
	if !strings.Contains(deckText(m), "Uzasadnienie") {
		t.Fatalf("decision %s", deckText(m))
	}
	if g.Nodes[0].Summary != "adds A" {
		t.Fatal("r changed the summary")
	}
}

type deckCommands struct{}

func (deckCommands) RecordDecision(ctx context.Context, cmd engine.DecisionCommand, actor engine.Actor) (engine.CommandResult, error) {
	return engine.CommandResult{}, nil
}
func (deckCommands) RecordFeedback(ctx context.Context, cmd engine.FeedbackCommand, actor engine.Actor) (engine.CommandResult, error) {
	return engine.CommandResult{}, nil
}
func (deckCommands) RequestAnalysis(ctx context.Context, cmd engine.RequestAnalysisCommand) (engine.JobRef, error) {
	return engine.JobRef{}, nil
}
func (deckCommands) LoadSession(ctx context.Context, id engine.SessionID) (engine.SessionAggregate, error) {
	return engine.SessionAggregate{}, nil
}

func deckSize(t *testing.T, m DeckModel, w, h int) DeckModel {
	t.Helper()
	next, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return next.(DeckModel)
}

func deckKey(t *testing.T, m DeckModel, code rune) DeckModel {
	t.Helper()
	next, _ := m.Update(tea.KeyPressMsg{Code: code, Text: string(code)})
	return next.(DeckModel)
}

func deckText(m DeckModel) string { return m.View().Content }
```

The `v` assertion on a hunk card must be tightened while implementing: start on the summary, press down until the body contains `A.java` and a diff marker, record that body, press `v`, and assert the body changed and no longer contains a `+` line that was only in HEAD or that it now shows the BASE text `class A {}` without `int x`. The snippet above is the failing shape. Replace the loose `+++` check with that BASE assertion in the same test before calling it done.

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/tui -count=1 -run TestDeckScreen`

Expected: FAIL with `undefined: NewDeck`

- [ ] **Step 3: Write minimal implementation**

Create `internal/tui/deck.go`:

```go
package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/walk"
)

// DeckInput is the stored graph and the blobs the deck renders.
type DeckInput struct {
	SessionID engine.SessionID
	Graph     review.Graph
	Blobs     map[string]walk.Blob
	Form      FormInput
}

// DeckModel is one full-screen card. It has no scroll offset.
type DeckModel struct {
	graph  review.Graph
	blobs  map[string]walk.Blob
	formIn FormInput
	width  int
	height int
	index  int
	mode   string
	anchor walk.Anchor
	form   *Form
}

// NewDeck starts on the summary card in DIFF.
func NewDeck(in DeckInput) DeckModel {
	return DeckModel{graph: in.Graph, blobs: in.Blobs, formIn: in.Form, mode: "DIFF", width: 80, height: 24}
}

func (m DeckModel) Init() tea.Cmd { return nil }

func (m DeckModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		if msg.Width > 0 {
			m.width = msg.Width
		}
		if msg.Height > 0 {
			m.height = msg.Height
		}
		if i := walk.Find(m.cards(), m.anchor); i >= 0 {
			m.index = i
		}
		return m, nil
	case tea.KeyPressMsg:
		return m.onKey(msg)
	default:
		return m, nil
	}
}

func (m DeckModel) onKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	cards := m.cards()
	if len(cards) == 0 {
		return m, nil
	}
	if m.index >= len(cards) {
		m.index = len(cards) - 1
	}
	if cards[m.index].Kind == walk.CardDecision && m.form != nil && k.Code != 'r' && k.Text != "r" {
		next, cmd := m.form.Update(k)
		m.form = &next
		return m, cmd
	}
	switch {
	case k.Code == tea.KeyUp:
		if m.index > 0 {
			m.index--
			m.anchor = anchorOf(cards[m.index])
		}
	case k.Code == tea.KeyDown:
		if m.index+1 < len(cards) {
			m.index++
			m.anchor = anchorOf(cards[m.index])
		}
	case k.Text == "v" || k.Code == 'v':
		if cards[m.index].Kind == walk.CardHunk {
			switch m.mode {
			case "DIFF":
				m.mode = "BASE"
			case "BASE":
				m.mode = "HEAD"
			default:
				m.mode = "DIFF"
			}
		}
	case k.Text == "r" || k.Code == 'r':
		m.index = len(cards) - 1
		m.anchor = anchorOf(cards[m.index])
		in := m.formIn
		in.Target = "ch"
		form, err := OpenForm(ActionReviewOpen, in)
		if err == nil {
			m.form = &form
		}
	}
	return m, nil
}

func (m DeckModel) View() tea.View {
	cards := m.cards()
	if len(cards) == 0 {
		return tea.NewView("")
	}
	index := m.index
	if index >= len(cards) {
		index = len(cards) - 1
	}
	card := cards[index]
	if card.Kind == walk.CardDecision && m.form != nil {
		return tea.NewView("Uzasadnienie\n" + m.form.FocusLabel() + "\n" + m.form.Text("rationale") + "\n" + m.form.Error())
	}
	if card.Kind == walk.CardHunk {
		body := card.Body
		switch m.mode {
		case "BASE":
			body = card.Path + "\n" + card.Base
		case "HEAD":
			body = card.Path + "\n" + card.Head
		}
		return tea.NewView(body)
	}
	return tea.NewView(card.Body)
}

func (m DeckModel) cards() []walk.Card {
	w, h := m.width, m.height
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	return walk.Deck(m.graph, m.blobs, w, h)
}

func anchorOf(c walk.Card) walk.Anchor {
	return walk.Anchor{Kind: string(c.Kind), NodeID: c.NodeID, Path: c.Path, Hunk: c.Hunk, Line: c.SourceLine}
}
```

`walk.CardDecision` and `walk.CardHunk` are `CardKind("decision")` and `CardKind("hunk")`. Declare them next to `CardKind` in `deck.go` in Task 7. `Card.Body` for a hunk already contains the path, so the default view shows `A.java`. BASE view also prints `card.Path`.

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/tui -count=1 -run TestDeckScreen`

Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/tui/deck.go internal/tui/deck_test.go
git commit -m "$(cat <<'EOF'
Show the review as one card at a time.

EOF
)"
```

---

### Task 9: Open the deck from tui

**Files:**
- Modify: `cmd/changegraph/review.go`
- Modify: `cmd/changegraph/author_cgo.go`
- Test: `cmd/changegraph/deck_test.go`

**Interfaces:**
- Consumes: `authorReview`, `walk.LoadBlobs`, `tui.NewDeck`, `git.Reader`
- Produces: `runTUI` runs `authorReview`, loads blobs through `git.Reader.Read`, and starts `tui.NewDeck`. It does not start the column `tui.New` model.

- [ ] **Step 1: Write the failing test**

Add `cmd/changegraph/deck_test.go` with build tag `cgo` matching `author_test.go`. It creates the same two-commit `Sample.java` repo as `TestAuthorReviewInstallsGraph`, runs `authorReview`, then calls a new helper:

```go
func loadDeck(ctx context.Context, repo string, g review.Graph) (map[string]walk.Blob, error)
```

Assert the blob for the sample path contains both committed bodies and `Err == ""`. Assert a tampered `ContentHash` on a copy of the node yields `Err` containing `hash mismatch` and an empty `Before`.

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./cmd/changegraph -count=1 -run TestLoadDeck`

Expected: FAIL with `undefined: loadDeck`

- [ ] **Step 3: Write minimal implementation**

```go
func loadDeck(ctx context.Context, repo string, g review.Graph) (map[string]walk.Blob, error) {
	reader, err := git.Open(repo, source.ChangeSet{Snapshot: g.Snapshot})
	if err != nil {
		return nil, err
	}
	return walk.LoadBlobs(ctx, g, reader.Read)
}
```

`git.Open` requires `Snapshot.RepoID` to match the absolute repo path when it is set. `authorReview` must store `review.RepoID` as that absolute path. The test uses the same absolute path it passed as `--repo`.

`runTUI` after `authorReview`:

```go
	store, err := sqlite.Open(ctx, filepath.Join(dir, sessionsDBName))
	agg, err := store.Load(ctx, engine.SessionID(sessionID))
	blobs, err := loadDeck(ctx, repo, agg.Graph)
	model := tui.NewDeck(tui.DeckInput{
		SessionID: engine.SessionID(sessionID),
		Graph:     agg.Graph,
		Blobs:     blobs,
		Form: tui.FormInput{
			Ctx: ctx, Commands: engine.NewSessionService(store, nil),
			SessionID: engine.SessionID(sessionID), ActorID: "human",
			Target: "ch", Snapshot: agg.Snapshot, Version: agg.Version,
		},
	})
	program := tea.NewProgram(model)
```

`engine.Service` must implement `tui.ReviewCommands`. If a method is missing, add a thin adapter in `cmd/changegraph/review.go` that forwards `RecordDecision`, `RecordFeedback`, `RequestAnalysis`, and `LoadSession` to the existing service. Do not change decision semantics.

Do not call `tui.New` from `runTUI`.

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./cmd/changegraph -count=1 -run 'TestLoadDeck|TestAuthorReview'`

Expected: PASS

Run: `go test ./internal/walk ./internal/tui -count=1`

Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add cmd/changegraph/review.go cmd/changegraph/author_cgo.go cmd/changegraph/deck_test.go
git commit -m "$(cat <<'EOF'
Open the card deck on the stored review.

EOF
)"
```

---

## Spec coverage

- Base graph, stable ids, `affects`, no architecture nodes, `not_analyzed`: Task 1.
- Packets, 20 symbols, 80-line prompt diff, 12000-character split, JSON rejection, `HUMAN`, `PASSED`, foreign id, foreign path: Task 2.
- Merge, last summary wins, 80-character title, agent provenance, risk edge, collision, `q-annotation` replace: Task 3.
- Gate ceiling, no quote at budget 0, one HTTP when the quote covers, `unconfigured`, `pricing_unavailable`, `batch_rejected`: Task 4.
- Session install, decisions kept, zero Java files, agent JSON, exit 0 when the base graph is stored: Task 5.
- Hash-checked git bytes, missing side is empty: Task 6.
- Card order, hunk split, `ciąg dalszy`, `brak diffa`, hash error card, zero-file deck, anchor: Task 7.
- Up/down do not scroll, `v` mode cycle, `r` jumps without saving: Task 8.
- `tui` uses the deck and git blobs: Task 9.

`provider_error` is the remaining `Annotate` branch for an error that is neither pricing nor `not configured`. Task 4's implementation maps it. Add this assertion to `TestAnnotate` in that task:

```go
	down := &scriptClient{err: errors.New("timeout")}
	_, status, err = Annotate(context.Background(), down, "model-a", g, files, ids, 200)
	if err != nil || !strings.HasPrefix(status, "provider_error") {
		t.Fatalf("provider %s", status)
	}
```

A question without `status` is covered by extending `TestPacketsAndParse` with one accepted document:

```go
	note, err := ParseBatch(`{"schemaVersion":"1.0","questions":[{"id":"q1","title":"why","summary":"because","targetId":"ch"}]}`, packets[0])
	if err != nil || note.Questions[0].Status != "hypothesis" {
		t.Fatalf("question %+v err %v", note.Questions, err)
	}
```

Context cancellation after the base install returns exit 0 from `authorReview` and does not merge a packet that did not finish. Task 5's implementation states that. The unit coverage is `Annotate` returning `ctx.Err()` without a summary from the cancelled packet: pass a client whose `Analyze` returns `context.Canceled` and assert the file summary is still empty.
