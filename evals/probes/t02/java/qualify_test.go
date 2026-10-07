//go:build cgo

package java_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	tree_sitter "github.com/tree-sitter/go-tree-sitter"
	tree_sitter_java "github.com/tree-sitter/tree-sitter-java/bindings/go"
)

func parseFile(path string) (*tree_sitter.Tree, []byte, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	parser := tree_sitter.NewParser()
	defer parser.Close()
	lang := tree_sitter.NewLanguage(tree_sitter_java.Language())
	if err := parser.SetLanguage(lang); err != nil {
		return nil, nil, err
	}
	tree := parser.Parse(src, nil)
	return tree, src, nil
}

func testdataPath(name string) string {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return name
	}
	return filepath.Join(filepath.Dir(file), "testdata", name)
}

func TestJava17TextBlocks(t *testing.T) {
	tree, _, err := parseFile(testdataPath("java17/TextBlocks.java"))
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()
	root := tree.RootNode()
	if root.HasError() {
		t.Fatalf("expected clean parse for Java 17 fixture, root=%s", root.Kind())
	}
	if root.Kind() != "program" {
		t.Fatalf("unexpected root kind %q", root.Kind())
	}
}

func TestJava21Record(t *testing.T) {
	tree, _, err := parseFile(testdataPath("java21/Point.java"))
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()
	if tree.RootNode().HasError() {
		t.Fatal("expected clean parse for Java 21 record fixture")
	}
}

func TestJava25ModuleImportUnsupported(t *testing.T) {
	tree, _, err := parseFile(testdataPath("java25/ModuleImport.java"))
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()
	if !tree.RootNode().HasError() {
		t.Fatal("tree-sitter-java v0.23.5 has no import-module production; Java 25 module import must stay an explicit unsupported parse")
	}
}

func TestInvalidJavaHasErrorNodes(t *testing.T) {
	tree, _, err := parseFile(testdataPath("invalid/Broken.java"))
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()
	if !tree.RootNode().HasError() {
		t.Fatal("expected parse errors for invalid fixture")
	}
}
