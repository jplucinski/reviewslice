package source

import (
	"errors"
	"fmt"

	"github.com/jedrz/changegraph/internal/review"
)

// ErrNotFound means the catalog has no entry for the ref path/side.
var ErrNotFound = errors.New("source not found")

// ErrHashMismatch means the ref content hash does not match catalog bytes.
var ErrHashMismatch = errors.New("source hash mismatch")

// File is one indexed source span.
type File struct {
	Path        string
	Side        review.Side
	ContentHash string
}

// Catalog resolves review.SourceRef against an immutable snapshot index (T61).
type Catalog interface {
	Lookup(ref review.SourceRef) (File, error)
}

// MapCatalog is an in-memory catalog for tests and fixtures.
type MapCatalog map[string]File

func catalogKey(ref review.SourceRef) string {
	return string(ref.Side) + "\x00" + ref.Path
}

// Lookup implements Catalog.
func (m MapCatalog) Lookup(ref review.SourceRef) (File, error) {
	f, ok := m[catalogKey(ref)]
	if !ok {
		return File{}, ErrNotFound
	}
	if ref.ContentHash != "" && f.ContentHash != ref.ContentHash {
		return File{}, ErrHashMismatch
	}
	return f, nil
}

// NewMapCatalog builds a catalog from files keyed by side+path.
func NewMapCatalog(files ...File) MapCatalog {
	m := make(MapCatalog, len(files))
	for _, f := range files {
		m[catalogKey(review.SourceRef{Side: f.Side, Path: f.Path})] = f
	}
	return m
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
	Snapshot      review.SnapshotRef
	Changes       []Change
	Omissions     []Omission
	DirtyManifest []DirtyFile
	Completeness  string
}

// Change is one path that differs between the base and head commits.
// An empty hash means that side has no blob.
type Change struct {
	Path     string
	BaseHash string
	HeadHash string
}

// Omission records a path the collector did not include, with a reason.
type Omission struct {
	Path   string
	Reason string
}

// DirtyFile is one worktree path covered by Snapshot.DirtyContentHash.
// Deleted is true when the worktree removed a blob that still exists at head.
type DirtyFile struct {
	Path        string
	ContentHash string
	Deleted     bool
}

// LanguageProfile configures Java indexing (T61 owns the full contract).
type LanguageProfile struct {
	// MaxDependencyFiles caps unchanged paths from DependencyPaths; zero means no cap.
	MaxDependencyFiles int
	// DependencyPaths lists extra repo-relative Java files for local deps/tests.
	DependencyPaths []string
}
