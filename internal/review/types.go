// Package review is the public domain contract for snapshot identity,
// source refs, provenance, and versioned API error codes.
package review

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// SupportedSchemaMajor is the only schema major accepted by this package.
// Minor versions of this major stay readable.
const SupportedSchemaMajor = 1

// Side is the snapshot side of a source ref. JSON values are BASE and HEAD.
type Side string

const (
	SideBase Side = "BASE"
	SideHead Side = "HEAD"
)

// AuthorKind is who produced a provenance record.
type AuthorKind string

const (
	AuthorHuman AuthorKind = "HUMAN"
	AuthorAgent AuthorKind = "AGENT"
	AuthorTool  AuthorKind = "TOOL"
)

// ProvenanceStatus is the epistemic status of a record.
// StatusUnknown is a real value and stays present in JSON.
type ProvenanceStatus string

const (
	StatusFact           ProvenanceStatus = "FACT"
	StatusInterpretation ProvenanceStatus = "INTERPRETATION"
	StatusHypothesis     ProvenanceStatus = "HYPOTHESIS"
	StatusUnknown        ProvenanceStatus = "UNKNOWN"
)

// SnapshotRef names the two revisions and an optional dirty-tree hash.
type SnapshotRef struct {
	RepoID           RepoID `json:"repoId"`
	BaseSHA          string `json:"baseSha"`
	HeadSHA          string `json:"headSha"`
	DirtyContentHash string `json:"dirtyContentHash,omitempty"`
}

// SourceRef locates a span on one side of a snapshot.
// SymbolID, StartLine, and EndLine are omitted from JSON when unset.
type SourceRef struct {
	Snapshot    SnapshotRef `json:"snapshot"`
	Side        Side        `json:"side"`
	Path        string      `json:"path"`
	SymbolID    SymbolID    `json:"symbolId,omitempty"`
	StartLine   int         `json:"startLine,omitempty"`
	EndLine     int         `json:"endLine,omitempty"`
	ContentHash string      `json:"contentHash"`
}

// Provenance records who produced a fact and under which schema.
type Provenance struct {
	AuthorKind    AuthorKind       `json:"authorKind"`
	AuthorID      AuthorID         `json:"authorId"`
	CreatedAt     time.Time        `json:"createdAt"`
	RunID         RunID            `json:"runId,omitempty"`
	ModelID       string           `json:"modelId,omitempty"`
	PromptVersion string           `json:"promptVersion,omitempty"`
	SchemaVersion string           `json:"schemaVersion"`
	Snapshot      SnapshotRef      `json:"snapshot"`
	Status        ProvenanceStatus `json:"status"`
}

// UnmarshalJSON rejects a schema major other than SupportedSchemaMajor.
func (p *Provenance) UnmarshalJSON(data []byte) error {
	type alias Provenance
	var doc alias
	if err := json.Unmarshal(data, &doc); err != nil {
		return &Error{Code: CodeInvalidInput, err: fmt.Errorf("provenance: %w", err)}
	}
	major, err := schemaMajor(doc.SchemaVersion)
	if err != nil {
		return &Error{Code: CodeInvalidInput, err: fmt.Errorf("schemaVersion: %w", err)}
	}
	if major != SupportedSchemaMajor {
		return &Error{Code: CodeUnsupportedSchema, err: fmt.Errorf("schemaVersion %q", doc.SchemaVersion)}
	}
	*p = Provenance(doc)
	return nil
}

func schemaMajor(v string) (int, error) {
	head, _, _ := strings.Cut(v, ".")
	if head == "" {
		return 0, fmt.Errorf("empty schemaVersion")
	}
	for _, r := range head {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("invalid schemaVersion %q", v)
		}
	}
	n, err := strconv.Atoi(head)
	if err != nil {
		return 0, fmt.Errorf("invalid schemaVersion %q: %w", v, err)
	}
	return n, nil
}
