//go:build cgo

package java

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	tree_sitter "github.com/tree-sitter/go-tree-sitter"
	tree_sitter_java "github.com/tree-sitter/tree-sitter-java/bindings/go"

	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
	"github.com/jedrz/changegraph/internal/source/git"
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
	lang := tree_sitter.NewLanguage(tree_sitter_java.Language())
	query, qerr := tree_sitter.NewQuery(lang, indexQuerySource)
	if qerr != nil {
		return nil, fmt.Errorf("java index query: %s", qerr.Error())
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
		file, syms, err := indexJavaFile(ctx, lang, query, changes.Snapshot, job.side, job.path, body)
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
	lang *tree_sitter.Language,
	query *tree_sitter.Query,
	snap review.SnapshotRef,
	side review.Side,
	path string,
	body []byte,
) (IndexedFile, []Symbol, error) {
	parser := tree_sitter.NewParser()
	defer parser.Close()
	if err := parser.SetLanguage(lang); err != nil {
		return IndexedFile{}, nil, err
	}
	tree := parser.Parse(body, nil)
	defer tree.Close()

	file := IndexedFile{
		File: source.File{Path: path, Side: side, ContentHash: hashBytes(body)},
		Bytes: slices.Clone(body),
	}
	root := tree.RootNode()
	completeness := "complete"
	if root.HasError() {
		completeness = "unknown"
		pos := root.StartPosition()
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
	query *tree_sitter.Query,
	tree *tree_sitter.Tree,
	body []byte,
	snap review.SnapshotRef,
	side review.Side,
	path string,
) ([]Symbol, error) {
	var pkgName string
	var typeOwners = make(map[string]review.SymbolID)
	var syms []Symbol
	testFramework := importsJUnit(tree.RootNode(), body)

	cursor := tree_sitter.NewQueryCursor()
	defer cursor.Close()
	captures := cursor.Captures(query, tree.RootNode(), body)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		match, idx := captures.Next()
		if match == nil {
			break
		}
		cap := match.Captures[idx]
		names := query.CaptureNames()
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

func importsJUnit(root *tree_sitter.Node, body []byte) bool {
	stack := []*tree_sitter.Node{root}
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if n.Kind() == "import_declaration" {
			text := strings.TrimSpace(n.Utf8Text(body))
			if strings.Contains(text, "junit") {
				return true
			}
			continue
		}
		for i := 0; i < int(n.ChildCount()); i++ {
			if c := n.Child(uint(i)); c != nil {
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

func methodDeclaration(node tree_sitter.Node) tree_sitter.Node {
	for cur := &node; cur != nil; cur = cur.Parent() {
		if cur.Kind() == "method_declaration" {
			return *cur
		}
	}
	return node
}

func enclosingType(node tree_sitter.Node, body []byte) string {
	for cur := &node; cur != nil; cur = cur.Parent() {
		switch cur.Kind() {
		case "class_declaration", "interface_declaration", "enum_declaration", "record_declaration":
			name := cur.ChildByFieldName("name")
			if name != nil {
				return strings.TrimSpace(name.Utf8Text(body))
			}
		}
	}
	return ""
}

func methodParams(methodNode tree_sitter.Node, body []byte) string {
	params := methodNode.ChildByFieldName("parameters")
	if params == nil {
		return ""
	}
	var parts []string
	for i := 0; i < int(params.ChildCount()); i++ {
		child := params.Child(uint(i))
		if child == nil || child.Kind() != "formal_parameter" {
			continue
		}
		typ := child.ChildByFieldName("type")
		if typ == nil {
			continue
		}
		parts = append(parts, strings.TrimSpace(typ.Utf8Text(body)))
	}
	return strings.Join(parts, ",")
}

func hasTestAnnotation(methodNode tree_sitter.Node, body []byte) bool {
	decl := methodDeclaration(methodNode)
	return strings.Contains(decl.Utf8Text(body), "@Test")
}
