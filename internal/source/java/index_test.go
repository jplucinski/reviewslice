//go:build cgo

package java

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
)

type memReader struct {
	base map[string][]byte
	head map[string][]byte
}

func (m memReader) Read(_ context.Context, side review.Side, path string) ([]byte, error) {
	switch side {
	case review.SideBase:
		if b, ok := m.base[path]; ok {
			return b, nil
		}
	case review.SideHead:
		if b, ok := m.head[path]; ok {
			return b, nil
		}
	}
	return nil, source.ErrNotFound
}

func q14Fixture() (source.ChangeSet, source.LanguageProfile, memReader) {
	base := readFixture("Service.java")
	headService := readFixture("Service.java")
	headDep := readFixture("Dep.java")
	headTest := readFixture("ServiceTest.java")
	snap := review.SnapshotRef{
		RepoID:  review.RepoID("/tmp/q14"),
		BaseSHA: "base",
		HeadSHA: "head",
	}
	changes := source.ChangeSet{
		Snapshot: snap,
		Changes: []source.Change{{
			Path:     "src/Service.java",
			BaseHash: contentHash(base),
			HeadHash: contentHash(headService),
		}},
	}
	profile := source.LanguageProfile{
		DependencyPaths: []string{
			"src/Dep.java",
			"src/ServiceTest.java",
		},
	}
	reader := memReader{
		base: map[string][]byte{"src/Service.java": base},
		head: map[string][]byte{
			"src/Service.java":     headService,
			"src/Dep.java":         headDep,
			"src/ServiceTest.java": headTest,
		},
	}
	return changes, profile, reader
}

func readFixture(name string) []byte {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		panic("runtime.Caller failed")
	}
	path := filepath.Join(filepath.Dir(file), "testdata", "q14", name)
	b, err := os.ReadFile(path)
	if err != nil {
		panic(err)
	}
	return b
}

func contentHash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func indexFixture(t *testing.T) *Catalog {
	changes, profile, reader := q14Fixture()
	cat, err := indexWithReader(t.Context(), changes, profile, reader)
	if err != nil {
		t.Fatalf("index: %v", err)
	}
	jc, ok := cat.(*Catalog)
	if !ok {
		t.Fatalf("catalog type = %T", cat)
	}
	return jc
}

func TestT14Stage1(t *testing.T) {
	t.Run("catalog_and_symbols", func(t *testing.T) {
		cat := indexFixture(t)
		if len(cat.Files()) < 4 {
			t.Fatalf("expected BASE/HEAD changed file plus dependency files, got %d", len(cat.Files()))
		}
		syms := cat.Symbols()
		if !hasSymbol(syms, "pkg:com.example") {
			t.Fatal("missing package symbol")
		}
		if !hasSymbol(syms, "import:java.util.List") {
			t.Fatal("missing import symbol")
		}
		if !hasSymbol(syms, "com.example.Service") {
			t.Fatal("missing type symbol")
		}
		if !hasSymbol(syms, "com.example.Service.run()") {
			t.Fatal("missing no-arg overload")
		}
		if !hasSymbol(syms, "com.example.Service.run(String)") && !hasSymbol(syms, "com.example.Service.run(java.lang.String)") {
			t.Fatal("missing String overload")
		}
		if !hasSymbolKind(syms, SymbolKindTest) {
			t.Fatal("missing test method symbol")
		}
		depOnly := slices.ContainsFunc(cat.Files(), func(f IndexedFile) bool {
			return f.Path == "src/Dep.java" && f.Side == review.SideHead
		})
		if !depOnly {
			t.Fatal("unchanged dependency file should be indexed on HEAD")
		}
	})
}

func TestT14Stage2(t *testing.T) {
	t.Run("unicode_crlf_lines", func(t *testing.T) {
		src := []byte("package com.example;\r\n// żółć\r\npublic class Lines {\r\n  void m() {}\r\n}\r\n")
		changes := source.ChangeSet{
			Snapshot: review.SnapshotRef{RepoID: review.RepoID("/tmp"), BaseSHA: "b", HeadSHA: "h"},
			Changes:  []source.Change{{Path: "Lines.java", HeadHash: "h"}},
		}
		reader := memReader{head: map[string][]byte{"Lines.java": src}}
		raw, err := indexWithReader(context.Background(), changes, source.LanguageProfile{}, reader)
		if err != nil {
			t.Fatal(err)
		}
		cat := raw.(*Catalog)
		var method Symbol
		for _, s := range cat.Symbols() {
			if s.Name == "m" && s.Kind == SymbolKindMethod {
				method = s
				break
			}
		}
		if method.StartLine != 4 {
			t.Fatalf("method line = %d, want 4 (CRLF + unicode comment)", method.StartLine)
		}
	})
	t.Run("invalid_source_unknown", func(t *testing.T) {
		src := readProbe("invalid/Broken.java")
		changes := source.ChangeSet{
			Snapshot: review.SnapshotRef{RepoID: review.RepoID("/tmp"), BaseSHA: "b", HeadSHA: "h"},
			Changes:  []source.Change{{Path: "Broken.java", HeadHash: "x"}},
		}
		reader := memReader{head: map[string][]byte{"Broken.java": src}}
		raw, err := indexWithReader(context.Background(), changes, source.LanguageProfile{}, reader)
		if err != nil {
			t.Fatal(err)
		}
		cat := raw.(*Catalog)
		if cat.Files()[0].Completeness != "unknown" {
			t.Fatalf("completeness = %q", cat.Files()[0].Completeness)
		}
		if len(cat.Files()[0].Diagnostics) == 0 {
			t.Fatal("expected parse diagnostic")
		}
	})
	t.Run("memory_loop_closes", func(t *testing.T) {
		changes, profile, reader := q14Fixture()
		for i := 0; i < 48; i++ {
			raw, err := indexWithReader(context.Background(), changes, profile, reader)
			if err != nil {
				t.Fatalf("iteration %d: %v", i, err)
			}
			if len(raw.(*Catalog).Symbols()) == 0 {
				t.Fatalf("iteration %d: empty symbols", i)
			}
		}
	})
}

func TestIndex(t *testing.T) {
	t.Run("lookup_file_metadata", func(t *testing.T) {
		cat := indexFixture(t)
		var headService IndexedFile
		for _, f := range cat.Files() {
			if f.Path == "src/Service.java" && f.Side == review.SideHead {
				headService = f
				break
			}
		}
		if headService.Path == "" {
			t.Fatal("missing head Service.java")
		}
		got, err := cat.Lookup(review.SourceRef{
			Side:        review.SideHead,
			Path:        headService.Path,
			ContentHash: headService.ContentHash,
		})
		if err != nil {
			t.Fatalf("lookup: %v", err)
		}
		if got.ContentHash != headService.ContentHash {
			t.Fatalf("hash mismatch: %q vs %q", got.ContentHash, headService.ContentHash)
		}
	})
	t.Run("java25_module_import_stays_unknown", func(t *testing.T) {
		src := readProbe("java25/ModuleImport.java")
		changes := source.ChangeSet{
			Snapshot: review.SnapshotRef{RepoID: review.RepoID("/tmp"), BaseSHA: "b", HeadSHA: "h"},
			Changes:  []source.Change{{Path: "M.java", HeadHash: "x"}},
		}
		reader := memReader{head: map[string][]byte{"M.java": src}}
		raw, err := indexWithReader(context.Background(), changes, source.LanguageProfile{}, reader)
		if err != nil {
			t.Fatal(err)
		}
		cat := raw.(*Catalog)
		files := cat.Files()
		if len(files) != 1 {
			t.Fatalf("files = %d", len(files))
		}
		if files[0].Completeness != "unknown" {
			t.Fatalf("completeness = %q, want unknown", files[0].Completeness)
		}
	})
}

func readProbe(name string) []byte {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		panic("runtime.Caller failed")
	}
	root := filepath.Join(filepath.Dir(file), "..", "..", "..", "evals", "probes", "t02", "java", "testdata", name)
	b, err := os.ReadFile(root)
	if err != nil {
		panic(err)
	}
	return b
}

func hasSymbol(syms []Symbol, id string) bool {
	return slices.ContainsFunc(syms, func(s Symbol) bool {
		return string(s.ID) == id
	})
}

func hasSymbolKind(syms []Symbol, kind SymbolKind) bool {
	return slices.ContainsFunc(syms, func(s Symbol) bool {
		return s.Kind == kind
	})
}
