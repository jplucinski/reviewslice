package source

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jedrz/changegraph/internal/review"
)

// SchemaVersion is the source-contract schema written by this package.
const SchemaVersion = "1.0"

// ErrNotFound means the catalog has no entry for the ref path/side.
var ErrNotFound = errors.New("source not found")

// ErrHashMismatch means the ref content hash does not match catalog bytes.
var ErrHashMismatch = errors.New("source hash mismatch")

// File is one indexed source file, including unchanged files read for
// dependencies or tests. Bytes are immutable once stored in a catalog.
type File struct {
	Path        string      `json:"path"`
	Side        review.Side `json:"side"`
	ContentHash string      `json:"contentHash"`
	Bytes       []byte      `json:"bytes"`
}

// Source is the catalog entry returned by Lookup.
type Source = File

// Catalog resolves review.SourceRef against an immutable snapshot index.
type Catalog interface {
	Lookup(ref review.SourceRef) (Source, error)
}

// MapCatalog is an in-memory catalog for tests and fixtures.
type MapCatalog map[string]File

func catalogKey(ref review.SourceRef) string {
	return string(ref.Side) + "\x00" + ref.Path
}

// Lookup implements Catalog.
func (m MapCatalog) Lookup(ref review.SourceRef) (Source, error) {
	f, ok := m[catalogKey(ref)]
	if !ok {
		return Source{}, ErrNotFound
	}
	if ref.ContentHash != "" && f.ContentHash != ref.ContentHash {
		return Source{}, ErrHashMismatch
	}
	return cloneFile(f), nil
}

// NewMapCatalog builds a catalog from files keyed by side+path.
func NewMapCatalog(files ...File) MapCatalog {
	m := make(MapCatalog, len(files))
	for _, f := range files {
		m[catalogKey(review.SourceRef{Side: f.Side, Path: f.Path})] = cloneFile(f)
	}
	return m
}

type memCatalog struct {
	files map[string]File
}

// NewCatalog indexes files for one snapshot. A declared hash must match
// SHA-256 of Bytes when bytes are present. The same path may exist on BASE
// and HEAD as two entries. Stored bytes are copies.
func NewCatalog(snapshot review.SnapshotRef, files []File) (Catalog, error) {
	_ = snapshot
	c := &memCatalog{files: make(map[string]File, len(files))}
	for _, f := range files {
		if f.Path == "" {
			return nil, fmt.Errorf("source path is required")
		}
		if f.Side != review.SideBase && f.Side != review.SideHead {
			return nil, fmt.Errorf("source side %q", f.Side)
		}
		if f.Bytes != nil && contentHash(f.Bytes) != f.ContentHash {
			return nil, fmt.Errorf("%w: %s", ErrHashMismatch, f.Path)
		}
		key := catalogKey(review.SourceRef{Side: f.Side, Path: f.Path})
		if _, ok := c.files[key]; ok {
			return nil, fmt.Errorf("duplicate source %s %s", f.Side, f.Path)
		}
		c.files[key] = cloneFile(f)
	}
	return c, nil
}

// Lookup implements Catalog.
func (c *memCatalog) Lookup(ref review.SourceRef) (Source, error) {
	f, ok := c.files[catalogKey(ref)]
	if !ok {
		return Source{}, ErrNotFound
	}
	if ref.ContentHash != "" && f.ContentHash != ref.ContentHash {
		return Source{}, ErrHashMismatch
	}
	return cloneFile(f), nil
}

func cloneFile(f File) File {
	f.Bytes = bytes.Clone(f.Bytes)
	return f
}

func contentHash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// String implements fmt for debugging in tests only.
func (f File) String() string {
	return fmt.Sprintf("%s:%s@%s", f.Side, f.Path, f.ContentHash)
}

const (
	// CompletenessComplete means every changed path was hashed.
	CompletenessComplete = "complete"
	// CompletenessPartial means at least one path was omitted.
	CompletenessPartial = "partial"
)

// ChangeSet is one immutable session: snapshot identity plus changed paths.
// DirtyManifest is the uncommitted overlay; it is not a second change list.
type ChangeSet struct {
	SchemaVersion string             `json:"schemaVersion"`
	Snapshot      review.SnapshotRef `json:"snapshot"`
	Changes       []Change           `json:"changes"`
	Omissions     []Omission         `json:"omissions"`
	DirtyManifest []DirtyFile        `json:"dirtyManifest"`
	Completeness  string             `json:"completeness"`
}

// Change is one path that differs between the base and head commits.
// An empty hash means that side has no blob.
type Change struct {
	Path     string `json:"path"`
	BaseHash string `json:"baseHash"`
	HeadHash string `json:"headHash"`
}

// Omission records a path the collector did not include, with a reason.
type Omission struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// DirtyFile is one worktree path covered by Snapshot.DirtyContentHash.
// Deleted is true when the worktree removed a blob that still exists at head.
type DirtyFile struct {
	Path        string `json:"path"`
	ContentHash string `json:"contentHash"`
	Deleted     bool   `json:"deleted"`
}

// MarshalJSON writes schema 1.0 and empty slices instead of null.
func (c ChangeSet) MarshalJSON() ([]byte, error) {
	type alias ChangeSet
	doc := alias(c)
	if doc.SchemaVersion == "" {
		doc.SchemaVersion = SchemaVersion
	}
	if doc.Changes == nil {
		doc.Changes = []Change{}
	}
	if doc.Omissions == nil {
		doc.Omissions = []Omission{}
	}
	if doc.DirtyManifest == nil {
		doc.DirtyManifest = []DirtyFile{}
	}
	return json.Marshal(doc)
}

// UnmarshalJSON rejects a schema major other than 1.
func (c *ChangeSet) UnmarshalJSON(data []byte) error {
	type alias ChangeSet
	var doc alias
	if err := json.Unmarshal(data, &doc); err != nil {
		return fmt.Errorf("change set: %w", err)
	}
	if err := requireSchema(doc.SchemaVersion); err != nil {
		return err
	}
	*c = ChangeSet(doc)
	return nil
}

// LanguageProfile configures Java indexing (T61 owns the full contract).
type LanguageProfile struct {
	// MaxDependencyFiles caps unchanged paths from DependencyPaths; zero means no cap.
	MaxDependencyFiles int
	// DependencyPaths lists extra repo-relative Java files for local deps/tests.
	DependencyPaths []string
}

// Certainty is how sure a candidate or fact is. Unknown stays unknown.
type Certainty string

const (
	// CertaintyUnknown means the candidate was not resolved.
	CertaintyUnknown Certainty = "unknown"
	// CertaintyFact means the value is backed by source bytes.
	CertaintyFact Certainty = "fact"
)

// Dependency is one resolved local relation.
type Dependency struct {
	From review.SourceRef `json:"from"`
	To   review.SourceRef `json:"to"`
	Kind string           `json:"kind"`
}

// Candidate is an unresolved name. Certainty unknown is not promoted to an edge.
type Candidate struct {
	Name       string             `json:"name"`
	Certainty  Certainty          `json:"certainty"`
	SourceRefs []review.SourceRef `json:"sourceRefs"`
}

// DependencyIndex is the local relation index for one snapshot.
type DependencyIndex struct {
	SchemaVersion string             `json:"schemaVersion"`
	Snapshot      review.SnapshotRef `json:"snapshot"`
	Edges         []Dependency       `json:"edges"`
	Unresolved    []Candidate        `json:"unresolved"`
}

// MarshalJSON writes schema 1.0 and empty slices instead of null.
func (d DependencyIndex) MarshalJSON() ([]byte, error) {
	type alias DependencyIndex
	doc := alias(d)
	if doc.SchemaVersion == "" {
		doc.SchemaVersion = SchemaVersion
	}
	if doc.Edges == nil {
		doc.Edges = []Dependency{}
	}
	if doc.Unresolved == nil {
		doc.Unresolved = []Candidate{}
	}
	for i := range doc.Unresolved {
		if doc.Unresolved[i].SourceRefs == nil {
			doc.Unresolved[i].SourceRefs = []review.SourceRef{}
		}
	}
	return json.Marshal(doc)
}

// UnmarshalJSON rejects a schema major other than 1.
func (d *DependencyIndex) UnmarshalJSON(data []byte) error {
	type alias DependencyIndex
	var doc alias
	if err := json.Unmarshal(data, &doc); err != nil {
		return fmt.Errorf("dependency index: %w", err)
	}
	if err := requireSchema(doc.SchemaVersion); err != nil {
		return err
	}
	*d = DependencyIndex(doc)
	return nil
}

func requireSchema(v string) error {
	if v == "" {
		return &review.Error{Code: review.CodeInvalidInput}
	}
	head, _, _ := strings.Cut(v, ".")
	for _, r := range head {
		if r < '0' || r > '9' {
			return &review.Error{Code: review.CodeInvalidInput}
		}
	}
	if head != "1" {
		return &review.Error{Code: review.CodeUnsupportedSchema}
	}
	return nil
}
