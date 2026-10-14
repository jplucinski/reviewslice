package source

import (
	"encoding/json"
	"fmt"

	"github.com/jedrz/changegraph/internal/review"
)

// FactValue is the typed payload of a fact.
type FactValue struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
}

// Fact is one source fact. Analysis does not own this type.
type Fact struct {
	Type       string             `json:"type"`
	Kind       string             `json:"kind"`
	Subject    string             `json:"subject"`
	Value      FactValue          `json:"value"`
	SourceRefs []review.SourceRef `json:"sourceRefs"`
	Certainty  Certainty          `json:"certainty"`
}

// Diagnostic is a source-catalog finding. It does not activate a graph.
type Diagnostic struct {
	Code    string `json:"code"`
	Path    string `json:"path,omitempty"`
	Message string `json:"message"`
}

// FactBatch is the facts collected for one snapshot.
type FactBatch struct {
	SchemaVersion string             `json:"schemaVersion"`
	Snapshot      review.SnapshotRef `json:"snapshot"`
	Facts         []Fact             `json:"facts"`
	Diagnostics   []Diagnostic       `json:"diagnostics"`
}

// MarshalJSON writes schema 1.0 and empty slices instead of null.
func (b FactBatch) MarshalJSON() ([]byte, error) {
	type alias FactBatch
	doc := alias(b)
	if doc.SchemaVersion == "" {
		doc.SchemaVersion = SchemaVersion
	}
	if doc.Facts == nil {
		doc.Facts = []Fact{}
	}
	if doc.Diagnostics == nil {
		doc.Diagnostics = []Diagnostic{}
	}
	for i := range doc.Facts {
		if doc.Facts[i].SourceRefs == nil {
			doc.Facts[i].SourceRefs = []review.SourceRef{}
		}
	}
	return json.Marshal(doc)
}

// UnmarshalJSON rejects a schema major other than 1.
func (b *FactBatch) UnmarshalJSON(data []byte) error {
	type alias FactBatch
	var doc alias
	if err := json.Unmarshal(data, &doc); err != nil {
		return fmt.Errorf("fact batch: %w", err)
	}
	if err := requireSchema(doc.SchemaVersion); err != nil {
		return err
	}
	*b = FactBatch(doc)
	return nil
}

// MigrationSource is one migration file kept with its bytes and hash.
type MigrationSource struct {
	SchemaVersion string      `json:"schemaVersion"`
	Path          string      `json:"path"`
	Side          review.Side `json:"side"`
	ContentHash   string      `json:"contentHash"`
	Bytes         []byte      `json:"bytes"`
}

// MarshalJSON writes schema 1.0.
func (m MigrationSource) MarshalJSON() ([]byte, error) {
	type alias MigrationSource
	doc := alias(m)
	if doc.SchemaVersion == "" {
		doc.SchemaVersion = SchemaVersion
	}
	if doc.Bytes == nil {
		doc.Bytes = []byte{}
	}
	return json.Marshal(doc)
}

// UnmarshalJSON rejects a schema major other than 1.
func (m *MigrationSource) UnmarshalJSON(data []byte) error {
	type alias MigrationSource
	var doc alias
	if err := json.Unmarshal(data, &doc); err != nil {
		return fmt.Errorf("migration source: %w", err)
	}
	if err := requireSchema(doc.SchemaVersion); err != nil {
		return err
	}
	*m = MigrationSource(doc)
	return nil
}
