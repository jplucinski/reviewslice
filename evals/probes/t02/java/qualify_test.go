package java_test

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/jedrz/changegraph/internal/source/syntax"
	"github.com/zema1/wasitter"
)

func parseFile(t *testing.T, path string) (*wasitter.Tree, func(), error) {
	t.Helper()
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	ctx := context.Background()
	sess, err := syntax.DefaultRegistry().Open(ctx, "java")
	if err != nil {
		return nil, nil, err
	}
	tree, err := sess.Parse(ctx, src)
	if err != nil {
		_ = sess.Close()
		return nil, nil, err
	}
	cleanup := func() {
		_ = tree.Close()
		_ = sess.Close()
	}
	return tree, cleanup, nil
}

func testdataPath(name string) string {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return name
	}
	return filepath.Join(filepath.Dir(file), "testdata", name)
}

func TestJava17TextBlocks(t *testing.T) {
	tree, cleanup, err := parseFile(t, testdataPath("java17/TextBlocks.java"))
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	root := tree.RootNode()
	if root.HasError() {
		t.Fatalf("expected clean parse for Java 17 fixture, root=%s", root.Type())
	}
	if root.Type() != "program" {
		t.Fatalf("unexpected root type %q", root.Type())
	}
}

func TestJava21Record(t *testing.T) {
	tree, cleanup, err := parseFile(t, testdataPath("java21/Point.java"))
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if tree.RootNode().HasError() {
		t.Fatal("expected clean parse for Java 21 record fixture")
	}
}

func TestJava25ModuleImportUnsupported(t *testing.T) {
	tree, cleanup, err := parseFile(t, testdataPath("java25/ModuleImport.java"))
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if !tree.RootNode().HasError() {
		t.Fatal("tree-sitter-java v0.23.5 has no import-module production; Java 25 module import must stay an explicit unsupported parse")
	}
}

func TestInvalidJavaHasErrorNodes(t *testing.T) {
	tree, cleanup, err := parseFile(t, testdataPath("invalid/Broken.java"))
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if !tree.RootNode().HasError() {
		t.Fatal("expected parse errors for invalid fixture")
	}
}
