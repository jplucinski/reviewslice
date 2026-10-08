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
