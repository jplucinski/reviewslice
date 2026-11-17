package walk

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jedrz/changegraph/internal/analysis"
	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
)

const (
	packetChars = 12000
	symbolCap   = 20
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
	Risks     []rawLink `json:"risks"`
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
	for i, packet := range packets {
		if err := ctx.Err(); err != nil {
			out, _ := finish(g, code, failed)
			return out, "", err
		}
		raw, err := policy.Execute(ctx, client, analysis.Request{
			AnalysisID: "annotation",
			AttemptID:  packetAttempt(i, packet),
			Model:      model,
			MaxTokens:  maxTokens,
			Messages:   []analysis.Message{{Role: "user", Content: packetJSON(packet)}},
		}, func(content string) error {
			_, parseErr := ParseBatch(content, packet)
			return parseErr
		})
		if err != nil {
			if ctx.Err() != nil {
				out, _ := finish(g, code, failed)
				return out, "", err
			}
			code = executeFailureCode(err, raw, code)
			failed = append(failed, packetIDs(packet)...)
			continue
		}
		if !raw.Complete {
			code = incompleteCode(raw, code)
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
	if errors.Is(err, analysis.ErrPricingUnavailable) || errors.Is(err, analysis.ErrBudgetExceeded) {
		return firstCode(current, "pricing_unavailable")
	}
	if strings.Contains(err.Error(), "not configured") {
		return firstCode(current, "unconfigured")
	}
	return firstCode(current, "provider_error")
}

func executeFailureCode(err error, raw analysis.ExecutionResult, current string) string {
	if code, ok := gapCode(raw.Gaps); ok {
		return firstCode(current, code)
	}
	return failureCode(err, current)
}

func incompleteCode(raw analysis.ExecutionResult, current string) string {
	if code, ok := gapCode(raw.Gaps); ok {
		return firstCode(current, code)
	}
	return firstCode(current, "provider_error")
}

func gapCode(gaps []string) (string, bool) {
	for _, gap := range gaps {
		switch gap {
		case "schema_invalid":
			return "batch_rejected", true
		case "budget_exhausted":
			return "pricing_unavailable", true
		}
	}
	return "", false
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

func packetAttempt(i int, packet Batch) string {
	sum := sha256.Sum256([]byte(packetJSON(packet)))
	return fmt.Sprintf("p%d-%s", i, hex.EncodeToString(sum[:4]))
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

// Install stores graph and leaves decisions already on the aggregate in place.
// CommandID includes the snapshot and a content hash; a different snapshot is a new command.
func Install(ctx context.Context, svc *engine.Service, id engine.SessionID, g review.Graph) error {
	if _, err := svc.UpdateSnapshot(ctx, engine.UpdateSnapshotCommand{
		CommandID: "snap-" + graphDigest(g),
		SessionID: id,
		Snapshot:  g.Snapshot,
	}); err != nil {
		return err
	}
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
	fmt.Fprintf(&b, "%s %s %s ", g.Snapshot.RepoID, g.Snapshot.BaseSHA, g.Snapshot.HeadSHA)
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
