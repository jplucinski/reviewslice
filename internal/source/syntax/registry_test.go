package syntax_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jedrz/changegraph/internal/source/syntax"
	"github.com/zema1/wasitter"
)

func TestDefaultRegistryResolvesAndParsesJava(t *testing.T) {
	reg := syntax.DefaultRegistry()

	lang, ok := reg.LanguageForPath("src/main/java/App.java")
	if !ok || lang != "java" {
		t.Fatalf("expected java for .java path, got (%q, %v)", lang, ok)
	}
	if _, ok := reg.LanguageForPath("README.md"); ok {
		t.Fatalf("expected unregistered extension to return false")
	}

	ctx := context.Background()
	sess, err := reg.Open(ctx, "java")
	if err != nil {
		t.Fatalf("Open(java): %v", err)
	}
	defer sess.Close()

	src := []byte("package demo;\npublic record Point(int x, int y) {}\n")
	tree, err := sess.Parse(ctx, src)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	defer tree.Close()

	root := tree.RootNode()
	if root.HasError() {
		t.Fatalf("expected clean parse, got error tree: %s", root.String())
	}
	if root.Type() != "program" {
		t.Fatalf("expected root type program, got %q", root.Type())
	}

	q, err := sess.NewQuery(`(record_declaration name: (identifier) @record.name)`)
	if err != nil {
		t.Fatalf("NewQuery: %v", err)
	}
	defer q.Close()

	cursor := wasitter.NewQueryCursor()
	defer cursor.Close()
	caps, err := cursor.Captures(q, root, src)
	if err != nil {
		t.Fatalf("Captures: %v", err)
	}
	if len(caps) != 1 || caps[0].Node.Utf8Text(src) != "Point" {
		t.Fatalf("expected single capture Point, got %d captures", len(caps))
	}
}

func TestRegistryUnknownLanguageAndCustomRegistration(t *testing.T) {
	reg := syntax.NewRegistry()
	_, err := reg.Open(context.Background(), "kotlin")
	if !errors.Is(err, syntax.ErrUnknownLanguage) {
		t.Fatalf("expected ErrUnknownLanguage, got %v", err)
	}

	err = reg.Register(syntax.GrammarSpec{
		Name:       "json",
		Extensions: []string{".json"},
		WASM:       wasitter.BuiltinJSONWASM(),
		ExportName: "json",
	})
	if err != nil {
		t.Fatalf("Register(json): %v", err)
	}

	lang, ok := reg.LanguageForPath("config/settings.JSON")
	if !ok || lang != "json" {
		t.Fatalf("expected json for .JSON, got (%q, %v)", lang, ok)
	}

	sess, err := reg.Open(context.Background(), "json")
	if err != nil {
		t.Fatalf("Open(json): %v", err)
	}
	defer sess.Close()

	tree, err := sess.Parse(context.Background(), []byte(`{"ok": true}`))
	if err != nil {
		t.Fatalf("Parse(json): %v", err)
	}
	defer tree.Close()
	if tree.RootNode().HasError() {
		t.Fatalf("expected valid JSON parse")
	}
}

func TestRegisterReplacesStaleExtensionsAndClose(t *testing.T) {
	ctx := context.Background()
	reg := syntax.NewRegistry()
	wasm := []byte{0, 'a', 's', 'm'}
	if err := reg.Register(syntax.GrammarSpec{Name: "Demo", Extensions: []string{"a", ".A", " .b "}, WASM: wasm}); err != nil {
		t.Fatalf("Register: %v", err)
	}
	wasm[0] = 9
	if lang, ok := reg.LanguageForPath("x.b"); !ok || lang != "demo" {
		t.Fatalf("expected demo for .b, got (%q, %v)", lang, ok)
	}
	if err := reg.Register(syntax.GrammarSpec{Name: "demo", Extensions: []string{".c"}, WASM: wasm}); err != nil {
		t.Fatalf("re-Register: %v", err)
	}
	for _, p := range []string{"x.a", "x.b"} {
		if _, ok := reg.LanguageForPath(p); ok {
			t.Fatalf("stale extension for %s still registered", p)
		}
	}
	if lang, ok := reg.LanguageForPath("x.c"); !ok || lang != "demo" {
		t.Fatalf("expected demo for .c, got (%q, %v)", lang, ok)
	}
	if err := reg.Close(ctx); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := reg.Close(ctx); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if _, err := reg.Open(ctx, "demo"); err == nil {
		t.Fatalf("expected Open after Close to fail")
	}
}
