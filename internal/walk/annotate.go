package walk

import (
	"encoding/json"
	"fmt"
	"strings"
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
	if len(file.Symbols) > symbolCap {
		out.Truncated = true
	}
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