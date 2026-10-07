//go:build !cgo

package java_test

import "testing"

func TestJavaQualificationSkippedWithoutCGO(t *testing.T) {
	t.Skip("tree-sitter Java qualification requires CGO and a C toolchain (T02.2)")
}
