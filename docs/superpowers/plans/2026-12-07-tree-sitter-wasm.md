# Tree-sitter WASM (Pure Go, Multi-Language) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Replace the CGO `go-tree-sitter` + `tree-sitter-java` bindings with a pure-Go WebAssembly Tree-sitter runtime (`wasitter` + `wazero`) behind a multi-language `internal/source/syntax` registry so the entire `changegraph` repository builds, tests, and cross-compiles with `CGO_ENABLED=0` and is ready to add more languages via `.wasm` grammars.

**Architecture:** Introduce `internal/source/syntax` wrapping `github.com/zema1/wasitter` (`wazero`) with a shared process-wide `wazero.CompilationCache`, language registration by name and file extension, and embedded `wasitter-java.wasm` (`tree-sitter-java v0.23.5`). Migrate `internal/source/java` (`index.go`, `resolve.go`), `internal/source/pipeline`, `cmd/changegraph`, T02 probes, CI workflows, and GoReleaser off CGO build tags, deleting all `*_nocgo.go` stubs and `CGO_REQUIRED` errors.

**Tech Stack:** Go 1.27.1, `github.com/zema1/wasitter v0.1.0`, `github.com/tetratelabs/wazero v1.10.1`, embedded `wasitter-java.wasm` (`tree-sitter-java v0.23.5`), GoReleaser v2, GitHub Actions.

## Global Constraints

- One Go module (`github.com/jedrz/changegraph`); consumer interfaces; `context.Context` on every I/O or WASM runtime creation/parse call; explicit `(T, error)` returns.
- Zero CGO across the entire repository once Task 4 finishes: `CGO_ENABLED=0 go test ./... -count=1` and `CGO_ENABLED=0 go build -trimpath ./cmd/changegraph` MUST pass on Windows, macOS, and Linux without a C compiler.
- Pin `github.com/zema1/wasitter v0.1.0` and verify `wasitter-java.wasm` SHA-256 equals `bdafeee7af6963461de9498f22f9e0a1893a2196bb410f20941a55fab0e24e88` (built from `tree-sitter/tree-sitter-java v0.23.5`).
- Include `THIRD_PARTY_NOTICES.txt` from the matching `wasitter v0.1.0` release in the repository and release archives (required by `wasitter`'s MIT distribution terms).
- Preserve exact existing symbol IDs, diagnostics, Java 17/21/25 qualification behavior (`Java 25 import module` stays an explicit `HasError()` unsupported parse), and CLI JSON output schemas.
- `wasitter` cleanup order: close `Query`, `QueryCursor`, `Tree`, and `Parser` **before** closing `Runtime` (LIFO `defer` order). Never share a `syntax.Session` concurrently across goroutines without synchronization.
- Stage only the files named in each task. Leave unrelated dirty files unstaged.

---

### Task 1: Add `wasitter` + embedded `wasitter-java.wasm` and build multi-language `internal/source/syntax`

**Files:**
- Create: `internal/source/syntax/grammars/wasitter-java.wasm` (downloaded & SHA-256 verified)
- Create: `internal/source/syntax/grammars/THIRD_PARTY_NOTICES.txt` (downloaded from `wasitter v0.1.0` release)
- Create: `internal/source/syntax/registry.go`
- Create: `internal/source/syntax/java.go`
- Test: `internal/source/syntax/registry_test.go`
- Modify: `go.mod`, `go.sum`

**Interfaces:**
- Consumes: `github.com/zema1/wasitter v0.1.0`, `github.com/tetratelabs/wazero`
- Produces:
  - `type GrammarSpec struct { Name string; Extensions []string; WASM []byte; ExportName string }`
  - `type Registry struct { ... }`
  - `func NewRegistry() *Registry`
  - `func DefaultRegistry() *Registry`
  - `func (r *Registry) Register(spec GrammarSpec) error`
  - `func (r *Registry) RegisterFile(name string, extensions []string, exportName string, wasmPath string) error`
  - `func (r *Registry) LanguageForPath(path string) (string, bool)`
  - `func (r *Registry) Languages() []string`
  - `func (r *Registry) Open(ctx context.Context, language string) (*Session, error)`
  - `type Session struct { ... }`
  - `func (s *Session) Language() *wasitter.Language`
  - `func (s *Session) Parse(ctx context.Context, src []byte) (*wasitter.Tree, error)`
  - `func (s *Session) NewQuery(pattern string) (*wasitter.Query, error)`
  - `func (s *Session) Close() error`
  - `var ErrUnknownLanguage = errors.New("syntax: unknown language")`

- [ ] **Step 1: Add `github.com/zema1/wasitter v0.1.0` and download verified `wasitter-java.wasm` + `THIRD_PARTY_NOTICES.txt`**

Run:
```bash
go get github.com/zema1/wasitter@v0.1.0
mkdir -p internal/source/syntax/grammars
curl -fsSL -o internal/source/syntax/grammars/wasitter-java.wasm \
  https://github.com/zema1/wasitter/releases/download/v0.1.0/wasitter-java.wasm
curl -fsSL -o internal/source/syntax/grammars/THIRD_PARTY_NOTICES.txt \
  https://github.com/zema1/wasitter/releases/download/v0.1.0/THIRD_PARTY_NOTICES.txt
sha256sum internal/source/syntax/grammars/wasitter-java.wasm
```
Expected SHA-256:
`bdafeee7af6963461de9498f22f9e0a1893a2196bb410f20941a55fab0e24e88  internal/source/syntax/grammars/wasitter-java.wasm`
(Abort if the hash does not match.)

- [ ] **Step 2: Write the failing test**

Create `internal/source/syntax/registry_test.go`:

```go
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
```

- [ ] **Step 3: Run test to verify it fails**

Run: `CGO_ENABLED=0 go test ./internal/source/syntax -count=1 -v`
Expected: FAIL with undefined `syntax.DefaultRegistry`, `syntax.NewRegistry`, `syntax.GrammarSpec`, `syntax.ErrUnknownLanguage`.

- [ ] **Step 4: Implement `internal/source/syntax/registry.go` and `internal/source/syntax/java.go`**

Create `internal/source/syntax/registry.go`:

```go
package syntax

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/tetratelabs/wazero"
	"github.com/zema1/wasitter"
)

// ErrUnknownLanguage is returned when a requested language is not registered.
var ErrUnknownLanguage = errors.New("syntax: unknown language")

// GrammarSpec describes one Tree-sitter WASM grammar module.
type GrammarSpec struct {
	Name       string
	Extensions []string
	WASM       []byte
	ExportName string
}

// Registry maps language names and file extensions to Tree-sitter WASM grammars
// and shares a wazero compilation cache across sessions.
type Registry struct {
	mu      sync.RWMutex
	specs   map[string]GrammarSpec
	extLang map[string]string
	cache   wazero.CompilationCache
}

// NewRegistry constructs an empty grammar registry with a shared wazero compilation cache.
func NewRegistry() *Registry {
	return &Registry{
		specs:   make(map[string]GrammarSpec),
		extLang: make(map[string]string),
		cache:   wazero.NewCompilationCache(),
	}
}

var (
	defaultOnce sync.Once
	defaultReg  *Registry
)

// DefaultRegistry returns the process-wide registry preloaded with bundled grammars.
func DefaultRegistry() *Registry {
	defaultOnce.Do(func() {
		defaultReg = NewRegistry()
		registerBuiltins(defaultReg)
	})
	return defaultReg
}

// Register adds or replaces a grammar spec by normalized language name.
func (r *Registry) Register(spec GrammarSpec) error {
	name := strings.ToLower(strings.TrimSpace(spec.Name))
	if name == "" {
		return fmt.Errorf("syntax: grammar name is required")
	}
	if len(spec.WASM) == 0 {
		return fmt.Errorf("syntax: grammar %q has empty WASM bytes", name)
	}
	normalized := GrammarSpec{
		Name:       name,
		WASM:       spec.WASM,
		ExportName: strings.TrimSpace(spec.ExportName),
	}
	if normalized.ExportName == "" {
		normalized.ExportName = name
	}
	for _, ext := range spec.Extensions {
		e := strings.ToLower(strings.TrimSpace(ext))
		if e == "" {
			continue
		}
		if !strings.HasPrefix(e, ".") {
			e = "." + e
		}
		normalized.Extensions = append(normalized.Extensions, e)
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.specs[name] = normalized
	for _, ext := range normalized.Extensions {
		r.extLang[ext] = name
	}
	return nil
}

// RegisterFile loads a grammar WASM file from disk and registers it.
func (r *Registry) RegisterFile(name string, extensions []string, exportName string, wasmPath string) error {
	data, err := os.ReadFile(wasmPath)
	if err != nil {
		return fmt.Errorf("syntax: read grammar %q (%s): %w", name, wasmPath, err)
	}
	return r.Register(GrammarSpec{
		Name:       name,
		Extensions: extensions,
		WASM:       data,
		ExportName: exportName,
	})
}

// LanguageForPath resolves a registered language name from a file path extension.
func (r *Registry) LanguageForPath(path string) (string, bool) {
	ext := strings.ToLower(filepath.Ext(path))
	if ext == "" {
		return "", false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	lang, ok := r.extLang[ext]
	return lang, ok
}

// Languages returns all registered language names in sorted order.
func (r *Registry) Languages() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, 0, len(r.specs))
	for name := range r.specs {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

// Session owns one sequential wasitter Runtime, Language, and Parser.
// Reuse a Session across multiple files in the same goroutine; close all Trees
// and Queries before calling Close.
type Session struct {
	rt     *wasitter.Runtime
	lang   *wasitter.Language
	parser *wasitter.Parser
}

// Open instantiates a new parser session for the named language.
func (r *Registry) Open(ctx context.Context, language string) (*Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	name := strings.ToLower(strings.TrimSpace(language))
	r.mu.RLock()
	spec, ok := r.specs[name]
	cache := r.cache
	r.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrUnknownLanguage, language)
	}

	opts := wasitter.RuntimeOptions{
		RuntimeConfig: wazero.NewRuntimeConfig().WithCompilationCache(cache),
	}
	rt, err := wasitter.NewRuntimeWithOptions(ctx, spec.WASM, opts)
	if err != nil {
		return nil, fmt.Errorf("syntax: create runtime for %s: %w", name, err)
	}
	lang, err := rt.LoadLanguage(spec.ExportName)
	if err != nil {
		_ = rt.Close()
		return nil, fmt.Errorf("syntax: load language %s: %w", name, err)
	}
	parser, err := wasitter.NewParserWithRuntime(rt)
	if err != nil {
		_ = lang.Close()
		_ = rt.Close()
		return nil, fmt.Errorf("syntax: create parser for %s: %w", name, err)
	}
	if err := parser.SetLanguage(lang); err != nil {
		_ = parser.Close()
		_ = lang.Close()
		_ = rt.Close()
		return nil, fmt.Errorf("syntax: set language %s: %w", name, err)
	}
	return &Session{rt: rt, lang: lang, parser: parser}, nil
}

// Language returns the underlying wasitter Language for query construction.
func (s *Session) Language() *wasitter.Language {
	return s.lang
}

// Parse parses UTF-8 source bytes using the session's language.
func (s *Session) Parse(ctx context.Context, src []byte) (*wasitter.Tree, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return s.parser.ParseContext(ctx, src, nil)
}

// NewQuery compiles a Tree-sitter S-expression query for this session's language.
func (s *Session) NewQuery(pattern string) (*wasitter.Query, error) {
	return wasitter.NewQuery(s.lang, pattern)
}

// Close releases parser, language, and runtime in reverse dependency order.
func (s *Session) Close() error {
	if s == nil {
		return nil
	}
	var firstErr error
	if s.parser != nil {
		if err := s.parser.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if s.lang != nil {
		if err := s.lang.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if s.rt != nil {
		if err := s.rt.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
```

Create `internal/source/syntax/java.go`:

```go
package syntax

import _ "embed"

//go:embed grammars/wasitter-java.wasm
var javaGrammarWASM []byte

func registerBuiltins(r *Registry) {
	if err := r.Register(GrammarSpec{
		Name:       "java",
		Extensions: []string{".java"},
		WASM:       javaGrammarWASM,
		ExportName: "java",
	}); err != nil {
		panic(err)
	}
}
```

- [ ] **Step 5: Run test to verify it passes with `CGO_ENABLED=0`**

Run: `CGO_ENABLED=0 go test ./internal/source/syntax -count=1 -v`
Expected: PASS (`TestDefaultRegistryResolvesAndParsesJava` and `TestRegistryUnknownLanguageAndCustomRegistration`).

- [ ] **Step 6: Commit**

```bash
git add go.mod go.sum internal/source/syntax/
git commit -m "feat(syntax): add multi-language Tree-sitter WASM registry with embedded Java grammar"
```

---

### Task 2: Migrate `internal/source/java` to `internal/source/syntax` (zero CGO)

**Files:**
- Modify: `internal/source/java/index.go`
- Modify: `internal/source/java/resolve.go`
- Modify: `internal/source/java/queries.go`
- Delete: `internal/source/java/index_nocgo.go`
- Delete: `internal/source/java/resolve_nocgo.go`
- Modify: `internal/source/java/index_test.go` (remove `//go:build cgo`)
- Modify: `internal/source/java/resolve_test.go` (remove `//go:build cgo`)
- Modify: `internal/source/java/spring_test.go` (remove `//go:build cgo`)
- Modify: `internal/source/java/contracts_test.go` (remove `//go:build cgo`)
- Modify: `internal/source/java/data_test.go` (remove `//go:build cgo`)

**Interfaces:**
- Consumes: `syntax.DefaultRegistry().Open(ctx, "java")`, `(*syntax.Session).Parse`, `(*syntax.Session).NewQuery`, `(*syntax.Session).Close`, `wasitter.NewQueryCursor`, `wasitter.Node`, `wasitter.Query`, `wasitter.Tree`
- Produces: unchanged public API of `internal/source/java` (`Index`, `Resolve`, `Catalog`, `IndexedFile`, `Symbol`, `SymbolKind`, `Diagnostic`, `DetectSpring`, `DetectContracts`, `DetectData`), now available under `CGO_ENABLED=0` with no `ErrCGORequired` stub.

- [ ] **Step 1: Verify existing `internal/source/java` tests currently fail or skip under `CGO_ENABLED=0`**

Run: `CGO_ENABLED=0 go test ./internal/source/java -count=1 -v`
Expected: `[no test files]` (all test files are currently gated behind `//go:build cgo`).

- [ ] **Step 2: Remove `//go:build cgo` from `queries.go` and delete `index_nocgo.go` and `resolve_nocgo.go`**

Replace `internal/source/java/queries.go` with:

```go
package java

import _ "embed"

//go:embed queries/index.scm
var indexQuerySource string
```

Delete `internal/source/java/index_nocgo.go` and `internal/source/java/resolve_nocgo.go`.

- [ ] **Step 3: Migrate `internal/source/java/index.go` from `go-tree-sitter` to `internal/source/syntax` + `wasitter`**

Key changes in `internal/source/java/index.go`:
- Remove `//go:build cgo`.
- Replace `tree_sitter` and `tree_sitter_java` imports with `"github.com/zema1/wasitter"` and `"github.com/jedrz/changegraph/internal/source/syntax"`.
- In `indexWithReader`: open one `sess, err := syntax.DefaultRegistry().Open(ctx, "java")` (`defer sess.Close()`), compile one `query, err := sess.NewQuery(indexQuerySource)` (`defer query.Close()`), and reuse `sess` across all jobs.
- In `indexJavaFile`: call `tree, err := sess.Parse(ctx, body)` (`defer tree.Close()`), use `root.StartPoint()` (replacing `StartPosition()`).
- In `extractSymbols`: iterate `captures, err := cursor.Captures(query, tree.RootNode(), body)` using `for _, cap := range captures` with `ctx.Err()` check.
- Update node helpers (`importsJUnit`, `methodDeclaration`, `enclosingType`, `methodParams`, `hasTestAnnotation`) to use value-type `wasitter.Node` (`!n.IsNull()`, `n.Type()` instead of `n.Kind()`, `int` child index).

Replace `internal/source/java/index.go` with:

```go
package java

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/zema1/wasitter"

	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
	"github.com/jedrz/changegraph/internal/source/git"
	"github.com/jedrz/changegraph/internal/source/syntax"
)

// SymbolKind classifies an indexed Java construct.
type SymbolKind string

const (
	SymbolKindPackage    SymbolKind = "package"
	SymbolKindImport     SymbolKind = "import"
	SymbolKindType       SymbolKind = "type"
	SymbolKindMethod     SymbolKind = "method"
	SymbolKindField      SymbolKind = "field"
	SymbolKindAnnotation SymbolKind = "annotation"
	SymbolKindTest       SymbolKind = "test"
)

// Symbol is one indexed declaration or import with a stable symbolId.
type Symbol struct {
	ID        review.SymbolID
	Kind      SymbolKind
	Name      string
	OwnerID   review.SymbolID
	Signature string
	Side      review.Side
	Path      string
	StartLine int
	EndLine   int
}

// Diagnostic records parse or qualification issues for one file side.
type Diagnostic struct {
	Path    string
	Side    review.Side
	Line    int
	Column  int
	Message string
	Kind    string
}

// IndexedFile is one Java source on a snapshot side with bytes and symbols.
type IndexedFile struct {
	source.File
	Bytes        []byte
	Symbols      []Symbol
	Diagnostics  []Diagnostic
	Completeness string
}

// Catalog is the syntax index output; it implements source.Catalog.
type Catalog struct {
	Snapshot  review.SnapshotRef
	files     map[string]IndexedFile
	symbols   []Symbol
	omissions []source.Omission
}

// Lookup returns file metadata for a source ref.
func (c *Catalog) Lookup(ref review.SourceRef) (source.File, error) {
	f, ok := c.files[catalogKey(ref.Side, ref.Path)]
	if !ok {
		return source.File{}, source.ErrNotFound
	}
	if ref.ContentHash != "" && f.ContentHash != ref.ContentHash {
		return source.File{}, source.ErrHashMismatch
	}
	out := f.File
	out.Bytes = slices.Clone(f.Bytes)
	return out, nil
}

// Files returns indexed sources in stable path order.
func (c *Catalog) Files() []IndexedFile {
	out := make([]IndexedFile, 0, len(c.files))
	for _, f := range c.files {
		out = append(out, f)
	}
	slices.SortFunc(out, func(a, b IndexedFile) int {
		if a.Side != b.Side {
			return strings.Compare(string(a.Side), string(b.Side))
		}
		return strings.Compare(a.Path, b.Path)
	})
	return out
}

// Symbols returns all indexed symbols in discovery order.
func (c *Catalog) Symbols() []Symbol {
	return slices.Clone(c.symbols)
}

// Omissions returns paths skipped because of limits or read failures.
func (c *Catalog) Omissions() []source.Omission {
	return slices.Clone(c.omissions)
}

// blobReader reads snapshot bytes for indexing.
type blobReader interface {
	Read(ctx context.Context, side review.Side, path string) ([]byte, error)
}

type gitReader struct {
	r *git.Reader
}

func (g gitReader) Read(ctx context.Context, side review.Side, path string) ([]byte, error) {
	return g.r.Read(ctx, side, path)
}

// Index parses Java sources for changes and configured dependency paths.
func Index(ctx context.Context, changes source.ChangeSet, profile source.LanguageProfile) (source.Catalog, error) {
	repo := string(changes.Snapshot.RepoID)
	if repo == "" {
		return nil, fmt.Errorf("snapshot repoId is required")
	}
	reader, err := git.Open(repo, changes)
	if err != nil {
		return nil, err
	}
	return indexWithReader(ctx, changes, profile, gitReader{r: reader})
}

func indexWithReader(ctx context.Context, changes source.ChangeSet, profile source.LanguageProfile, reader blobReader) (source.Catalog, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	jobs := planIndexJobs(changes, profile)
	cat := &Catalog{
		Snapshot: changes.Snapshot,
		files:    make(map[string]IndexedFile, len(jobs)),
	}
	if len(jobs) == 0 {
		return cat, nil
	}

	sess, err := syntax.DefaultRegistry().Open(ctx, "java")
	if err != nil {
		return nil, fmt.Errorf("java syntax session: %w", err)
	}
	defer sess.Close()

	query, err := sess.NewQuery(indexQuerySource)
	if err != nil {
		return nil, fmt.Errorf("java index query: %w", err)
	}
	defer query.Close()

	for _, job := range jobs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		body, err := reader.Read(ctx, job.side, job.path)
		if err != nil {
			if errorsIsNotFound(err) {
				continue
			}
			cat.omissions = append(cat.omissions, source.Omission{
				Path:   job.path,
				Reason: fmt.Sprintf("read %s: %v", job.side, err),
			})
			continue
		}
		file, syms, err := indexJavaFile(ctx, sess, query, changes.Snapshot, job.side, job.path, body)
		if err != nil {
			return nil, err
		}
		cat.files[catalogKey(job.side, job.path)] = file
		cat.symbols = append(cat.symbols, syms...)
	}
	return cat, nil
}

type indexJob struct {
	side review.Side
	path string
}

func planIndexJobs(changes source.ChangeSet, profile source.LanguageProfile) []indexJob {
	seen := make(map[string]struct{})
	var jobs []indexJob
	add := func(side review.Side, path string) {
		if !isJavaPath(path) {
			return
		}
		key := string(side) + "\x00" + path
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		jobs = append(jobs, indexJob{side: side, path: path})
	}
	for _, ch := range changes.Changes {
		if ch.BaseHash != "" {
			add(review.SideBase, ch.Path)
		}
		if ch.HeadHash != "" {
			add(review.SideHead, ch.Path)
		}
	}
	deps := profile.DependencyPaths
	if profile.MaxDependencyFiles > 0 && len(deps) > profile.MaxDependencyFiles {
		deps = deps[:profile.MaxDependencyFiles]
	}
	for _, path := range deps {
		add(review.SideBase, path)
		add(review.SideHead, path)
	}
	slices.SortFunc(jobs, func(a, b indexJob) int {
		if a.side != b.side {
			return strings.Compare(string(a.side), string(b.side))
		}
		return strings.Compare(a.path, b.path)
	})
	return jobs
}

func isJavaPath(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".java")
}

func catalogKey(side review.Side, path string) string {
	return string(side) + "\x00" + path
}

func hashBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func errorsIsNotFound(err error) bool {
	return err != nil && (err == source.ErrNotFound || strings.Contains(err.Error(), "not found"))
}

func indexJavaFile(
	ctx context.Context,
	sess *syntax.Session,
	query *wasitter.Query,
	snap review.SnapshotRef,
	side review.Side,
	path string,
	body []byte,
) (IndexedFile, []Symbol, error) {
	tree, err := sess.Parse(ctx, body)
	if err != nil {
		return IndexedFile{}, nil, err
	}
	defer tree.Close()

	file := IndexedFile{
		File:  source.File{Path: path, Side: side, ContentHash: hashBytes(body)},
		Bytes: slices.Clone(body),
	}
	root := tree.RootNode()
	completeness := "complete"
	if root.HasError() {
		completeness = "unknown"
		pos := root.StartPoint()
		file.Diagnostics = append(file.Diagnostics, Diagnostic{
			Path: path, Side: side,
			Line: int(pos.Row) + 1, Column: int(pos.Column) + 1,
			Message: "parse tree has error nodes",
			Kind:    "parse_error",
		})
	}
	file.Completeness = completeness

	syms, err := extractSymbols(ctx, query, tree, body, snap, side, path)
	if err != nil {
		return IndexedFile{}, nil, err
	}
	file.Symbols = syms
	return file, syms, nil
}

func extractSymbols(
	ctx context.Context,
	query *wasitter.Query,
	tree *wasitter.Tree,
	body []byte,
	snap review.SnapshotRef,
	side review.Side,
	path string,
) ([]Symbol, error) {
	var pkgName string
	typeOwners := make(map[string]review.SymbolID)
	var syms []Symbol
	root := tree.RootNode()
	testFramework := importsJUnit(root, body)

	cursor := wasitter.NewQueryCursor()
	defer cursor.Close()
	captures, err := cursor.Captures(query, root, body)
	if err != nil {
		return nil, err
	}
	names := query.CaptureNames()
	for _, cap := range captures {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var name string
		if int(cap.Index) < len(names) {
			name = names[cap.Index]
		}
		text := strings.TrimSpace(cap.Node.Utf8Text(body))
		startLine, _ := lineCol(body, int(cap.Node.StartByte()))
		endLine, _ := lineCol(body, int(cap.Node.EndByte()))

		switch {
		case name == "package":
			pkgName = text
			id := review.SymbolID("pkg:" + text)
			syms = append(syms, Symbol{
				ID: id, Kind: SymbolKindPackage, Name: text,
				Side: side, Path: path, StartLine: startLine, EndLine: endLine,
			})
		case name == "import":
			if strings.HasPrefix(text, "module ") {
				syms = append(syms, Symbol{
					ID: review.SymbolID("import:" + text), Kind: SymbolKindImport, Name: text,
					Side: side, Path: path, StartLine: startLine, EndLine: endLine,
				})
				continue
			}
			syms = append(syms, Symbol{
				ID: review.SymbolID("import:" + text), Kind: SymbolKindImport, Name: text,
				Side: side, Path: path, StartLine: startLine, EndLine: endLine,
			})
		case name == "class.name", name == "interface.name", name == "enum.name", name == "record.name":
			owner := qualify(pkgName, text)
			id := review.SymbolID(owner)
			typeOwners[text] = id
			syms = append(syms, Symbol{
				ID: id, Kind: SymbolKindType, Name: text, OwnerID: review.SymbolID("pkg:" + pkgName),
				Side: side, Path: path, StartLine: startLine, EndLine: endLine,
			})
		case name == "method.name":
			methodNode := methodDeclaration(cap.Node)
			ownerType := enclosingType(methodNode, body)
			ownerID := typeOwners[ownerType]
			if ownerID == "" {
				ownerID = review.SymbolID(qualify(pkgName, ownerType))
			}
			params := methodParams(methodNode, body)
			sig := text + "(" + params + ")"
			id := review.SymbolID(string(ownerID) + "." + sig)
			kind := SymbolKindMethod
			if testFramework && hasTestAnnotation(cap.Node, body) {
				kind = SymbolKindTest
			}
			syms = append(syms, Symbol{
				ID: id, Kind: kind, Name: text, OwnerID: ownerID, Signature: sig,
				Side: side, Path: path, StartLine: startLine, EndLine: endLine,
			})
		case name == "field.name":
			ownerType := enclosingType(cap.Node, body)
			ownerID := typeOwners[ownerType]
			if ownerID == "" {
				ownerID = review.SymbolID(qualify(pkgName, ownerType))
			}
			id := review.SymbolID(string(ownerID) + "#" + text)
			syms = append(syms, Symbol{
				ID: id, Kind: SymbolKindField, Name: text, OwnerID: ownerID,
				Side: side, Path: path, StartLine: startLine, EndLine: endLine,
			})
		case name == "annotation", name == "marker.annotation":
			id := review.SymbolID("@" + text)
			syms = append(syms, Symbol{
				ID: id, Kind: SymbolKindAnnotation, Name: text,
				Side: side, Path: path, StartLine: startLine, EndLine: endLine,
			})
		}
	}
	return syms, nil
}

func importsJUnit(root wasitter.Node, body []byte) bool {
	if root.IsNull() {
		return false
	}
	stack := []wasitter.Node{root}
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if n.Type() == "import_declaration" {
			text := strings.TrimSpace(n.Utf8Text(body))
			if strings.Contains(text, "junit") {
				return true
			}
			continue
		}
		for i := 0; i < n.ChildCount(); i++ {
			if c := n.Child(i); !c.IsNull() {
				stack = append(stack, c)
			}
		}
	}
	return false
}

func qualify(pkg, simple string) string {
	if pkg == "" {
		return simple
	}
	return pkg + "." + simple
}

func lineCol(src []byte, byteOffset int) (line, col int) {
	line, col = 1, 1
	if byteOffset <= 0 {
		return line, col
	}
	if byteOffset > len(src) {
		byteOffset = len(src)
	}
	for i := 0; i < byteOffset; i++ {
		switch src[i] {
		case '\n':
			line++
			col = 1
		case '\r':
			// CRLF: line break counted on \n; lone \r ignored for column.
		default:
			col++
		}
	}
	return line, col
}

func methodDeclaration(node wasitter.Node) wasitter.Node {
	for cur := node; !cur.IsNull(); cur = cur.Parent() {
		if cur.Type() == "method_declaration" {
			return cur
		}
	}
	return node
}

func enclosingType(node wasitter.Node, body []byte) string {
	for cur := node; !cur.IsNull(); cur = cur.Parent() {
		switch cur.Type() {
		case "class_declaration", "interface_declaration", "enum_declaration", "record_declaration":
			name := cur.ChildByFieldName("name")
			if !name.IsNull() {
				return strings.TrimSpace(name.Utf8Text(body))
			}
		}
	}
	return ""
}

func methodParams(methodNode wasitter.Node, body []byte) string {
	params := methodNode.ChildByFieldName("parameters")
	if params.IsNull() {
		return ""
	}
	var parts []string
	for i := 0; i < params.ChildCount(); i++ {
		child := params.Child(i)
		if child.IsNull() || child.Type() != "formal_parameter" {
			continue
		}
		typ := child.ChildByFieldName("type")
		if typ.IsNull() {
			continue
		}
		parts = append(parts, strings.TrimSpace(typ.Utf8Text(body)))
	}
	return strings.Join(parts, ",")
}

func hasTestAnnotation(methodNode wasitter.Node, body []byte) bool {
	decl := methodDeclaration(methodNode)
	return strings.Contains(decl.Utf8Text(body), "@Test")
}
```

- [ ] **Step 4: Migrate `internal/source/java/resolve.go` from `go-tree-sitter` to `internal/source/syntax` + `wasitter`**

Update `internal/source/java/resolve.go`:
- Remove `//go:build cgo`.
- Replace `tree_sitter` and `tree_sitter_java` imports with `"github.com/zema1/wasitter"` and `"github.com/jedrz/changegraph/internal/source/syntax"`.
- In `Resolve`: replace `lang := tree_sitter.NewLanguage(tree_sitter_java.Language())` with:

```go
	files := jc.Files()
	if len(files) == 0 {
		return source.DependencyIndex{Snapshot: jc.Snapshot}, nil
	}
	sess, err := syntax.DefaultRegistry().Open(ctx, "java")
	if err != nil {
		return source.DependencyIndex{}, fmt.Errorf("java syntax session: %w", err)
	}
	defer sess.Close()
```

- Update the call in `Resolve` loop from `findInvocations(ctx, lang, file.Bytes)` to `findInvocations(ctx, sess, file.Bytes)`.
- Replace `findInvocations`, `argCount`, `enclosingMethodID`, and `packageNameAt` with:

```go
func findInvocations(ctx context.Context, sess *syntax.Session, body []byte) ([]invocation, error) {
	tree, err := sess.Parse(ctx, body)
	if err != nil {
		return nil, err
	}
	defer tree.Close()

	root := tree.RootNode()
	var out []invocation
	var walk func(n wasitter.Node)
	walk = func(n wasitter.Node) {
		if n.IsNull() || ctx.Err() != nil {
			return
		}
		if n.Type() == "method_invocation" {
			nameNode := n.ChildByFieldName("name")
			if nameNode.IsNull() {
				goto children
			}
			line, _ := lineCol(body, int(nameNode.StartByte()))
			obj := ""
			if objNode := n.ChildByFieldName("object"); !objNode.IsNull() {
				obj = strings.TrimSpace(objNode.Utf8Text(body))
			}
			argsNode := n.ChildByFieldName("arguments")
			out = append(out, invocation{
				Name:     strings.TrimSpace(nameNode.Utf8Text(body)),
				ArgCount: argCount(argsNode, body),
				Object:   obj,
				Line:     line,
				CallerID: enclosingMethodID(line, body, root),
			})
		}
	children:
		for i := 0; i < n.ChildCount(); i++ {
			if c := n.Child(i); !c.IsNull() {
				walk(c)
			}
		}
	}
	walk(root)
	return out, nil
}

func argCount(argsNode wasitter.Node, body []byte) int {
	if argsNode.IsNull() || argsNode.Type() == "" {
		return 0
	}
	count := 0
	for i := 0; i < argsNode.ChildCount(); i++ {
		child := argsNode.Child(i)
		if child.IsNull() {
			continue
		}
		switch child.Type() {
		case "(", ")", ",":
			continue
		default:
			count++
		}
	}
	return count
}

func enclosingMethodID(line int, body []byte, root wasitter.Node) review.SymbolID {
	var found review.SymbolID
	var walk func(n wasitter.Node)
	walk = func(n wasitter.Node) {
		if n.IsNull() {
			return
		}
		if n.Type() == "method_declaration" {
			name := n.ChildByFieldName("name")
			if name.IsNull() {
				return
			}
			start, _ := lineCol(body, int(n.StartByte()))
			end, _ := lineCol(body, int(n.EndByte()))
			if line >= start && line <= end {
				owner := enclosingType(n, body)
				params := methodParams(n, body)
				methodName := strings.TrimSpace(name.Utf8Text(body))
				pkg := packageNameAt(root, body, int(n.StartByte()))
				ownerQName := qualify(pkg, owner)
				found = review.SymbolID(ownerQName + "." + methodName + "(" + params + ")")
			}
		}
		for i := 0; i < n.ChildCount(); i++ {
			if c := n.Child(i); !c.IsNull() {
				walk(c)
			}
		}
	}
	walk(root)
	return found
}

func packageNameAt(root wasitter.Node, body []byte, offset int) string {
	var pkg string
	var walk func(n wasitter.Node)
	walk = func(n wasitter.Node) {
		if n.IsNull() {
			return
		}
		if n.Type() == "package_declaration" && int(n.EndByte()) <= offset {
			text := strings.TrimSpace(n.Utf8Text(body))
			text = strings.TrimPrefix(text, "package ")
			text = strings.TrimSuffix(text, ";")
			pkg = strings.TrimSpace(text)
		}
		for i := 0; i < n.ChildCount(); i++ {
			if c := n.Child(i); !c.IsNull() {
				walk(c)
			}
		}
	}
	walk(root)
	return pkg
}
```

- [ ] **Step 5: Remove `//go:build cgo` from all 5 test files in `internal/source/java/`**

Remove the leading `//go:build cgo` line (and blank line after it) from:
- `internal/source/java/index_test.go`
- `internal/source/java/resolve_test.go`
- `internal/source/java/spring_test.go`
- `internal/source/java/contracts_test.go`
- `internal/source/java/data_test.go`

- [ ] **Step 6: Run all Java source tests with `CGO_ENABLED=0`**

Run: `CGO_ENABLED=0 go test ./internal/source/java -count=1 -v`
Expected: PASS across all tests (`index_test.go`, `resolve_test.go`, `spring_test.go`, `contracts_test.go`, `data_test.go`).

- [ ] **Step 7: Commit**

```bash
git add -A internal/source/java/
git commit -m "refactor(java): switch indexer and resolver to WASM Tree-sitter without CGO"
```

---

### Task 3: Remove CGO build tags and `*_nocgo.go` stubs from `pipeline`, `analysis`, and `cmd/changegraph`

**Files:**
- Modify: `internal/source/pipeline/pipeline.go` (remove `//go:build cgo`)
- Modify: `internal/source/pipeline/pipeline_test.go` (remove `//go:build cgo`)
- Modify: `internal/analysis/context_test.go` (remove `//go:build cgo`)
- Rename & modify: `cmd/changegraph/index_cgo.go` -> `cmd/changegraph/index.go` (remove `//go:build cgo`)
- Rename & modify: `cmd/changegraph/author_cgo.go` -> `cmd/changegraph/author.go` (remove `//go:build cgo`)
- Delete: `cmd/changegraph/index_nocgo.go`
- Delete: `cmd/changegraph/author_nocgo.go`
- Modify: `cmd/changegraph/index_test.go` (remove `//go:build cgo`)
- Modify: `cmd/changegraph/author_test.go` (remove `//go:build cgo`)
- Modify: `cmd/changegraph/deck_test.go` (remove `//go:build cgo`)

**Interfaces:**
- Consumes: pure-Go `internal/source/java` (`Index`, `Resolve`, `Catalog`, detectors) from Task 2
- Produces: unconditionally compiled `pipeline.CollectFacts`, `indexCommand()`, `authorReview()` under `CGO_ENABLED=0`; zero `CGO_REQUIRED` error paths in CLI.

- [ ] **Step 1: Verify `cmd/changegraph` currently returns `CGO_REQUIRED` under `CGO_ENABLED=0`**

Run: `CGO_ENABLED=0 go test ./internal/source/pipeline ./cmd/changegraph -count=1`
Expected: `pipeline` has `[no test files]` or build error; `cmd/changegraph` skips `index_test.go`/`author_test.go`/`deck_test.go`.

- [ ] **Step 2: Remove `//go:build cgo` from `pipeline` and `analysis`**

Remove the `//go:build cgo` directive and trailing blank line from:
- `internal/source/pipeline/pipeline.go`
- `internal/source/pipeline/pipeline_test.go`
- `internal/analysis/context_test.go`

- [ ] **Step 3: Promote `cmd/changegraph/index_cgo.go` & `author_cgo.go` to unconditional files and delete stubs**

```bash
git mv cmd/changegraph/index_cgo.go cmd/changegraph/index.go
git mv cmd/changegraph/author_cgo.go cmd/changegraph/author.go
git rm cmd/changegraph/index_nocgo.go cmd/changegraph/author_nocgo.go
```

Remove the `//go:build cgo` directive and trailing blank line from:
- `cmd/changegraph/index.go`
- `cmd/changegraph/author.go`
- `cmd/changegraph/index_test.go`
- `cmd/changegraph/author_test.go`
- `cmd/changegraph/deck_test.go`

- [ ] **Step 4: Run tests and build CLI binary with `CGO_ENABLED=0`**

Run:
```bash
CGO_ENABLED=0 go test ./internal/source/pipeline ./internal/analysis ./cmd/changegraph -count=1 -v
CGO_ENABLED=0 go build -trimpath -o /dev/null ./cmd/changegraph
```
Expected: All tests PASS and `go build` exits 0 with `CGO_ENABLED=0`.

- [ ] **Step 5: Commit**

```bash
git add -A internal/source/pipeline/ internal/analysis/context_test.go cmd/changegraph/
git commit -m "refactor(cli,pipeline): drop CGO build tags and CGO_REQUIRED stubs"
```

---

### Task 4: Migrate T02 qualification probes and remove CGO Tree-sitter dependencies from `go.mod`

**Files:**
- Modify: `evals/probes/t02/java/qualify_test.go`
- Delete: `evals/probes/t02/java/qualify_nocgo_test.go`
- Modify: `evals/probes/t02/cgobuild/main.go`
- Delete: `evals/probes/t02/cgobuild/main_stub.go`
- Modify: `go.mod`, `go.sum`

**Interfaces:**
- Consumes: `internal/source/syntax` (`DefaultRegistry().Open(ctx, "java")`, `(*Session).Parse`, `(*Session).Close`), `wasitter.Tree`
- Produces: pure-Go T02 Java 17/21/25 qualification tests and pure-Go build probe; `go.mod` completely free of `github.com/tree-sitter/go-tree-sitter` and `github.com/tree-sitter/tree-sitter-java`.

- [ ] **Step 1: Update `evals/probes/t02/java/qualify_test.go` and delete `qualify_nocgo_test.go`**

Delete `evals/probes/t02/java/qualify_nocgo_test.go`.

Replace `evals/probes/t02/java/qualify_test.go` with:

```go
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
```

- [ ] **Step 2: Update `evals/probes/t02/cgobuild/main.go` and delete `main_stub.go`**

Delete `evals/probes/t02/cgobuild/main_stub.go`.

Replace `evals/probes/t02/cgobuild/main.go` with:

```go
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
```

- [ ] **Step 3: Tidy `go.mod` and verify zero CGO Tree-sitter imports remain**

Run:
```bash
go mod tidy
CGO_ENABLED=0 go test ./... -count=1
CGO_ENABLED=0 go build -trimpath -o /dev/null ./cmd/changegraph
CGO_ENABLED=0 go run ./evals/probes/t02/cgobuild
```
Expected:
- `github.com/tree-sitter/go-tree-sitter` and `github.com/tree-sitter/tree-sitter-java` are gone from `go.mod`.
- `go test ./...` passes 100% with `CGO_ENABLED=0` (including all `evals/probes/t02/java` fixtures).
- `go build` and `go run ./evals/probes/t02/cgobuild` exit 0 with `CGO_ENABLED=0`.

- [ ] **Step 4: Commit**

```bash
git add -A evals/probes/t02/ go.mod go.sum
git commit -m "chore(deps): drop CGO tree-sitter dependencies and migrate T02 probes to WASM"
```

---

### Task 5: Update GoReleaser, GitHub Actions CI, and documentation for `CGO_ENABLED=0`

**Files:**
- Modify: `.goreleaser.yaml`
- Modify: `.github/workflows/check.yml`
- Modify: `.github/workflows/release.yml`
- Modify: `.github/workflows/t02-qualify.yml`
- Modify: `README.md:150-170`
- Modify: `docs/GO-DESIGN.md:30-55`
- Modify: `docs/qualification/t02.md`

**Interfaces:**
- Consumes: pure-Go `changegraph` build (`CGO_ENABLED=0`) from Task 4
- Produces: zero-CGO release archives (including `internal/source/syntax/grammars/THIRD_PARTY_NOTICES.txt`), simplified CI without MinGW/C compiler installation, updated build docs without `CGO_REQUIRED`.

- [ ] **Step 1: Update `.goreleaser.yaml` to `CGO_ENABLED=0` and bundle `THIRD_PARTY_NOTICES.txt`**

Replace `.goreleaser.yaml` with:

```yaml
version: 2

project_name: changegraph

builds:
  - id: windows-amd64
    main: ./cmd/changegraph
    binary: changegraph
    env:
      - CGO_ENABLED=0
    flags:
      - -trimpath
    ldflags:
      - -X main.releaseVersion={{ .Version }}
    goos:
      - windows
    goarch:
      - amd64
  - id: linux-amd64
    main: ./cmd/changegraph
    binary: changegraph
    env:
      - CGO_ENABLED=0
    flags:
      - -trimpath
    ldflags:
      - -X main.releaseVersion={{ .Version }}
    goos:
      - linux
    goarch:
      - amd64
  - id: linux-arm64
    main: ./cmd/changegraph
    binary: changegraph
    env:
      - CGO_ENABLED=0
    flags:
      - -trimpath
    ldflags:
      - -X main.releaseVersion={{ .Version }}
    goos:
      - linux
    goarch:
      - arm64
  - id: darwin-amd64
    main: ./cmd/changegraph
    binary: changegraph
    env:
      - CGO_ENABLED=0
    flags:
      - -trimpath
    ldflags:
      - -X main.releaseVersion={{ .Version }}
    goos:
      - darwin
    goarch:
      - amd64
  - id: darwin-arm64
    main: ./cmd/changegraph
    binary: changegraph
    env:
      - CGO_ENABLED=0
    flags:
      - -trimpath
    ldflags:
      - -X main.releaseVersion={{ .Version }}
    goos:
      - darwin
    goarch:
      - arm64

archives:
  - id: changegraph
    formats:
      - tar.gz
    name_template: "{{ .ProjectName }}_{{ .Version }}_{{ .Os }}_{{ .Arch }}"
    format_overrides:
      - goos: windows
        formats:
          - zip
    files:
      - src: internal/source/syntax/grammars/THIRD_PARTY_NOTICES.txt
        dst: THIRD_PARTY_NOTICES.txt

checksum:
  name_template: checksums.txt
  algorithm: sha256

changelog:
  disable: true

snapshot:
  version_template: "{{ .Version }}-snapshot"
```

- [ ] **Step 2: Update `.github/workflows/check.yml`, `release.yml`, and `t02-qualify.yml`**

In `.github/workflows/check.yml`, enforce `CGO_ENABLED: "0"` at job level:

```yaml
jobs:
  go:
    runs-on: ubuntu-latest
    env:
      CGO_ENABLED: "0"
```

In `.github/workflows/release.yml`, remove the `C compiler` (`build-essential`) and `MinGW` (`msys2/setup-msys2`) steps — Go cross-compiles all 5 targets cleanly without a C toolchain.

In `.github/workflows/t02-qualify.yml`:
- Remove `Install mingw (Windows)` steps from both `cgo-build` and `parser-and-tui`.
- Set `CGO_ENABLED: "0"` on the probe builds (`go build -trimpath -o ... ./evals/probes/t02/cgobuild`) and `go test ./evals/probes/t02/java/ -count=1 -v` (remove `-linkmode=external -extldflags=-static` and `msys2 {0}` shell).
- Update `Dependency audit (Linux)` so it handles statically linked pure-Go binaries cleanly (since `ldd` exits non-zero with `not a dynamic executable` on static ELF binaries):
  ```yaml
      - name: Dependency audit (Linux)
        if: matrix.goos == 'linux'
        run: |
          out=$(ldd ./cgobuild-probe 2>&1 || true)
          echo "$out"
          ! echo "$out" | grep -q 'not found'
  ```

- [ ] **Step 3: Update `README.md`, `docs/GO-DESIGN.md`, and `docs/qualification/t02.md`**

In `README.md` (`Building and Testing`):
- Update line 154 to state:
  `Requires Go 1.27.1 (see go.mod). Builds with CGO_ENABLED=0 (no C compiler required); Tree-sitter runs in WebAssembly via wazero. The compiled binary does not require Go or a JDK at runtime; Git is required to inspect revisions.`
- Remove the `CGO_REQUIRED` caveat.

In `docs/GO-DESIGN.md`:
- Update the Java syntax row in the dependency table to `github.com/zema1/wasitter` + `github.com/tetratelabs/wazero` + embedded `wasitter-java.wasm` (`tree-sitter-java v0.23.5`), noting pure-Go WASM execution, shared compilation cache, and `Session.Close()` lifetime.

In `docs/qualification/t02.md`:
- Record the ADR update: Tree-sitter Java moved from CGO `go-tree-sitter` to pure-Go WASM via `github.com/zema1/wasitter v0.1.0` (`tree-sitter-java v0.23.5`), eliminating C toolchain requirements across all 5 OS/arch targets while keeping Java 17/21/25 qualification parity and enabling future languages via additional `.wasm` grammars in `internal/source/syntax`.

- [ ] **Step 4: Run full pure-Go verification including cross-compilation**

Run:
```bash
gofmt -l .
CGO_ENABLED=0 go vet ./...
CGO_ENABLED=0 go test ./... -count=1
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -o /dev/null ./cmd/changegraph
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o /dev/null ./cmd/changegraph
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -trimpath -o /dev/null ./cmd/changegraph
```
Expected: empty `gofmt` output, `go vet` exit 0, all tests PASS, and all three cross-compiled OS/arch builds exit 0 with `CGO_ENABLED=0`.

- [ ] **Step 5: Commit**

```bash
git add .goreleaser.yaml .github/workflows/check.yml .github/workflows/release.yml .github/workflows/t02-qualify.yml README.md docs/GO-DESIGN.md docs/qualification/t02.md
git commit -m "chore(ci,docs): switch release, CI, and docs to pure-Go WASM builds (CGO_ENABLED=0)"
```

---

## Future Language Onboarding Pattern (Post-Plan)

Once this plan is complete, adding a new language (e.g., Go, TypeScript, Python, Rust — all prebuilt in `wasitter v0.1.0` releases) requires zero CGO changes:

1. Download `wasitter-<lang>.wasm` from the matching `wasitter` release, verify its SHA-256 against `SHA256SUMS`, and embed it in `internal/source/syntax/<lang>.go` (registering name + file extensions in `registerBuiltins`).
2. Add `internal/source/<lang>/` with `queries/index.scm`, `index.go`, and `resolve.go` consuming `syntax.DefaultRegistry().Open(ctx, "<lang>")` and implementing `source.Catalog` / `source.DependencyIndex`.
3. Dispatch by file extension in `internal/source/pipeline/pipeline.go` using `syntax.DefaultRegistry().LanguageForPath(path)`.
