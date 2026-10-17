//go:build !cgo

package java

import (
	"context"

	"github.com/jedrz/changegraph/internal/source"
)

// Resolve builds a local dependency index; unavailable without CGO.
func Resolve(_ context.Context, _ source.Catalog) (source.DependencyIndex, error) {
	return source.DependencyIndex{}, ErrCGORequired
}
