// Command cgobuild verifies cross-platform pure-Go WASM Tree-sitter Java loading (T02.3).
package main

import (
	"context"

	"github.com/jedrz/changegraph/internal/source/syntax"
)

func main() {
	ctx := context.Background()
	sess, err := syntax.DefaultRegistry().Open(ctx, "java")
	if err != nil {
		panic(err)
	}
	defer sess.Close()
	tree, err := sess.Parse(ctx, []byte("class Probe {}"))
	if err != nil {
		panic(err)
	}
	defer tree.Close()
	if tree.RootNode().HasError() {
		panic("unexpected parse error in probe")
	}
}
