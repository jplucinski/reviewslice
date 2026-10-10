//go:build !cgo

package java

import (
	"context"
	"errors"

	"github.com/jedrz/changegraph/internal/source"
)

// ErrCGORequired means the Java indexer needs CGO and a C toolchain.
var ErrCGORequired = errors.New("java index requires CGO")

// Index builds a syntax index; unavailable without CGO.
func Index(_ context.Context, _ source.ChangeSet, _ source.LanguageProfile) (source.Catalog, error) {
	return nil, ErrCGORequired
}
