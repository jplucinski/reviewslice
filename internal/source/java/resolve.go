package java

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/zema1/wasitter"

	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
	"github.com/jedrz/changegraph/internal/source/syntax"
)

const maxResolveCacheEntries = 4096

// Resolve links unambiguous local method references inside one java.Catalog snapshot.
func Resolve(ctx context.Context, catalog source.Catalog) (source.DependencyIndex, error) {
	jc, ok := catalog.(*Catalog)
	if !ok {
		return source.DependencyIndex{}, fmt.Errorf("java resolve requires *java.Catalog, got %T", catalog)
	}
	if err := ctx.Err(); err != nil {
		return source.DependencyIndex{}, err
	}

	files := jc.Files()
	if len(files) == 0 {
		return source.DependencyIndex{Snapshot: jc.Snapshot}, nil
	}
	sess, err := syntax.DefaultRegistry().Open(ctx, "java")
	if err != nil {
		return source.DependencyIndex{}, fmt.Errorf("java syntax session: %w", err)
	}
	defer sess.Close()

	tables := buildSymbolTables(jc.Symbols())
	for _, file := range files {
		explicit, wild := parseImportsFromJava(file.Bytes)
		key := fileKey(file.Side, file.Path)
		if tables.imports[key] == nil {
			tables.imports[key] = make(map[string]string)
		}
		for k, v := range explicit {
			tables.imports[key][k] = v
		}
		tables.wildcards[key] = append(tables.wildcards[key], wild...)
	}
	idx := source.DependencyIndex{Snapshot: jc.Snapshot}
	seenEdges := make(map[string]struct{})
	seenUnresolved := make(map[string]struct{})
	cache := make(map[string]resolveOutcome, maxResolveCacheEntries)

	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return source.DependencyIndex{}, err
		}
		if len(file.Bytes) == 0 {
			continue
		}
		fileCtx := makeFileContext(jc.Snapshot, file, tables)
		invocations, err := findInvocations(ctx, sess, file.Bytes)
		if err != nil {
			return source.DependencyIndex{}, fmt.Errorf("parse %s %s: %w", file.Side, file.Path, err)
		}
		for _, inv := range invocations {
			out := resolveInvocation(fileCtx, tables, inv, cache)
			callerRef := review.SourceRef{
				Snapshot:    jc.Snapshot,
				Side:        file.Side,
				Path:        file.Path,
				ContentHash: file.ContentHash,
				SymbolID:    inv.CallerID,
				StartLine:   inv.Line,
				EndLine:     inv.Line,
			}
			switch out.status {
			case resolveResolved:
				key := edgeKey(callerRef, out.target, "call")
				if _, ok := seenEdges[key]; ok {
					continue
				}
				seenEdges[key] = struct{}{}
				idx.Edges = append(idx.Edges, source.Dependency{
					From: callerRef,
					To:   out.target,
					Kind: "call",
				})
			case resolveUnknown:
				name := out.unresolvedName
				if name == "" {
					continue
				}
				if _, ok := seenUnresolved[name]; ok {
					continue
				}
				seenUnresolved[name] = struct{}{}
				idx.Unresolved = append(idx.Unresolved, source.Candidate{
					Name:       name,
					Certainty:  source.CertaintyUnknown,
					SourceRefs: []review.SourceRef{callerRef},
				})
			}
		}
	}

	slices.SortFunc(idx.Edges, func(a, b source.Dependency) int {
		if c := strings.Compare(a.From.Path, b.From.Path); c != 0 {
			return c
		}
		if c := strings.Compare(string(a.From.Side), string(b.From.Side)); c != 0 {
			return c
		}
		if c := strings.Compare(string(a.To.SymbolID), string(b.To.SymbolID)); c != 0 {
			return c
		}
		return strings.Compare(string(a.From.SymbolID), string(b.From.SymbolID))
	})
	slices.SortFunc(idx.Unresolved, func(a, b source.Candidate) int {
		return strings.Compare(a.Name, b.Name)
	})
	return idx, nil
}

type symbolTables struct {
	pkgByFile  map[string]string
	imports    map[string]map[string]string
	wildcards  map[string][]string
	types      map[string]map[string]Symbol
	methods    map[string]map[string][]Symbol
	methodByID map[string]map[review.SymbolID]Symbol
}

func buildSymbolTables(syms []Symbol) symbolTables {
	t := symbolTables{
		pkgByFile:  make(map[string]string),
		imports:    make(map[string]map[string]string),
		wildcards:  make(map[string][]string),
		types:      make(map[string]map[string]Symbol),
		methods:    make(map[string]map[string][]Symbol),
		methodByID: make(map[string]map[review.SymbolID]Symbol),
	}
	for _, s := range syms {
		key := fileKey(s.Side, s.Path)
		switch s.Kind {
		case SymbolKindPackage:
			t.pkgByFile[key] = s.Name
		case SymbolKindImport:
			if t.imports[key] == nil {
				t.imports[key] = make(map[string]string)
			}
			parseImport(s.Name, t.imports[key], t.wildcards, key)
		case SymbolKindType:
			if t.types[key] == nil {
				t.types[key] = make(map[string]Symbol)
			}
			t.types[key][string(s.ID)] = s
			t.types[key][s.Name] = s
		case SymbolKindMethod, SymbolKindTest:
			if t.methods[key] == nil {
				t.methods[key] = make(map[string][]Symbol)
			}
			t.methods[key][s.Name] = append(t.methods[key][s.Name], s)
			if t.methodByID[key] == nil {
				t.methodByID[key] = make(map[review.SymbolID]Symbol)
			}
			t.methodByID[key][s.ID] = s
		}
	}
	return t
}

func parseImport(name string, explicit map[string]string, wildcards map[string][]string, fileKey string) {
	name = strings.TrimPrefix(name, "import ")
	name = strings.TrimSuffix(name, ";")
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	if strings.HasSuffix(name, ".*") {
		pkg := strings.TrimSuffix(name, ".*")
		wildcards[fileKey] = append(wildcards[fileKey], pkg)
		return
	}
	if idx := strings.LastIndex(name, "."); idx >= 0 {
		simple := name[idx+1:]
		explicit[simple] = name
	}
}

type resolveFile struct {
	side review.Side
	path string
	hash string
	pkg  string
	key  string
	snap review.SnapshotRef
}

func makeFileContext(snap review.SnapshotRef, file IndexedFile, tables symbolTables) resolveFile {
	key := fileKey(file.Side, file.Path)
	return resolveFile{
		side: file.Side,
		path: file.Path,
		hash: file.ContentHash,
		pkg:  tables.pkgByFile[key],
		key:  key,
		snap: snap,
	}
}

func fileKey(side review.Side, path string) string {
	return string(side) + "\x00" + path
}

type invocation struct {
	Name     string
	ArgCount int
	Object   string
	Line     int
	CallerID review.SymbolID
}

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

type resolveStatus int

const (
	resolveResolved resolveStatus = 1
	resolveUnknown  resolveStatus = 2
)

type resolveOutcome struct {
	status         resolveStatus
	target         review.SourceRef
	unresolvedName string
}

func resolveInvocation(fc resolveFile, tables symbolTables, inv invocation, cache map[string]resolveOutcome) resolveOutcome {
	cacheKey := fc.key + "\x00" + inv.Name + "\x00" + inv.Object + "\x00" + fmt.Sprint(inv.ArgCount)
	if len(cache) < maxResolveCacheEntries {
		if hit, ok := cache[cacheKey]; ok {
			return hit
		}
	}
	out := resolveInvocationInner(fc, tables, inv)
	if len(cache) < maxResolveCacheEntries {
		cache[cacheKey] = out
	}
	return out
}

func resolveInvocationInner(fc resolveFile, tables symbolTables, inv invocation) resolveOutcome {
	if inv.Name == "" {
		return resolveOutcome{status: resolveUnknown}
	}
	ownerQName, unresolved := receiverType(fc, tables, inv.Object)
	if unresolved != "" {
		return resolveOutcome{status: resolveUnknown, unresolvedName: unresolved}
	}
	if ownerQName == "" {
		ownerQName = qualify(fc.pkg, enclosingTypeName(fc, tables))
	}
	if ownerQName == "" {
		return resolveOutcome{
			status:         resolveUnknown,
			unresolvedName: qualify(fc.pkg, inv.Name),
		}
	}

	typeKey := ownerQName
	if sym, ok := findTypeInSnapshot(fc, tables, typeKey); ok {
		typeKey = string(sym.ID)
	}
	methods := collectMethods(fc, tables, ownerQName, typeKey, inv.Name)
	if len(methods) == 0 {
		return resolveOutcome{
			status:         resolveUnknown,
			unresolvedName: ownerQName + "." + inv.Name,
		}
	}
	matches := filterByArity(methods, inv.ArgCount)
	if len(matches) == 1 {
		m := matches[0]
		return resolveOutcome{
			status: resolveResolved,
			target: review.SourceRef{
				Snapshot:    fc.snap,
				Side:        m.Side,
				Path:        m.Path,
				ContentHash: fileHashForSide(fc, tables, m),
				SymbolID:    m.ID,
				StartLine:   m.StartLine,
				EndLine:     m.EndLine,
			},
		}
	}
	if len(matches) > 1 {
		return resolveOutcome{
			status:         resolveUnknown,
			unresolvedName: ownerQName + "." + inv.Name,
		}
	}
	if len(methods) > 1 {
		return resolveOutcome{
			status:         resolveUnknown,
			unresolvedName: ownerQName + "." + inv.Name,
		}
	}
	return resolveOutcome{
		status:         resolveUnknown,
		unresolvedName: ownerQName + "." + inv.Name,
	}
}

func receiverType(fc resolveFile, tables symbolTables, object string) (qualified string, unresolved string) {
	if object == "" {
		return "", ""
	}
	if strings.Contains(object, ".") {
		return "", object + ".*"
	}
	if imp, ok := tables.imports[fc.key][object]; ok {
		return imp, ""
	}
	for _, pkg := range tables.wildcards[fc.key] {
		q := pkg + "." + object
		if sym, ok := findTypeInSnapshot(fc, tables, q); ok {
			return string(sym.ID), ""
		}
	}
	if sym, ok := tables.types[fc.key][object]; ok {
		return string(sym.ID), ""
	}
	local := qualify(fc.pkg, object)
	if sym, ok := findTypeInSnapshot(fc, tables, local); ok {
		return string(sym.ID), ""
	}
	if _, ok := tables.imports[fc.key][object]; !ok {
		for imp := range tables.imports[fc.key] {
			if strings.HasSuffix(imp, "."+object) {
				return imp, ""
			}
		}
	}
	return "", object
}

func findTypeInSnapshot(fc resolveFile, tables symbolTables, qname string) (Symbol, bool) {
	for key, types := range tables.types {
		if !strings.HasPrefix(key, string(fc.side)+"\x00") {
			continue
		}
		if s, ok := types[qname]; ok {
			return s, true
		}
	}
	return Symbol{}, false
}

func enclosingTypeName(fc resolveFile, tables symbolTables) string {
	for qname, sym := range tables.types[fc.key] {
		if sym.Kind == SymbolKindType && qname == sym.Name {
			return sym.Name
		}
	}
	return ""
}

func collectMethods(fc resolveFile, tables symbolTables, ownerQName, typeKey, name string) []Symbol {
	var out []Symbol
	for key, byName := range tables.methods {
		if !strings.HasPrefix(key, string(fc.side)+"\x00") {
			continue
		}
		for _, m := range byName[name] {
			owner := string(m.OwnerID)
			if owner == typeKey || owner == ownerQName || strings.HasPrefix(string(m.ID), ownerQName+".") {
				out = append(out, m)
			}
		}
	}
	return out
}

func filterByArity(methods []Symbol, argCount int) []Symbol {
	var out []Symbol
	for _, m := range methods {
		if paramCount(m.Signature) == argCount {
			out = append(out, m)
		}
	}
	return out
}

func paramCount(signature string) int {
	open := strings.Index(signature, "(")
	close := strings.LastIndex(signature, ")")
	if open < 0 || close <= open+1 {
		return 0
	}
	inner := strings.TrimSpace(signature[open+1 : close])
	if inner == "" {
		return 0
	}
	return len(strings.Split(inner, ","))
}

func fileHashForSide(fc resolveFile, tables symbolTables, m Symbol) string {
	if m.Path == fc.path && m.Side == fc.side {
		return fc.hash
	}
	return ""
}

func edgeKey(from, to review.SourceRef, kind string) string {
	return string(from.Side) + from.Path + string(from.SymbolID) + string(to.Side) + to.Path + string(to.SymbolID) + kind
}

var javaImportLine = regexp.MustCompile(`(?m)^\s*import\s+(?:static\s+)?([a-zA-Z_][\w.]*(?:\.\*)?)\s*;`)

func parseImportsFromJava(body []byte) (explicit map[string]string, wildcards []string) {
	explicit = make(map[string]string)
	for _, m := range javaImportLine.FindAllStringSubmatch(string(body), -1) {
		if len(m) < 2 {
			continue
		}
		path := strings.TrimSpace(m[1])
		if strings.HasSuffix(path, ".*") {
			wildcards = append(wildcards, strings.TrimSuffix(path, ".*"))
			continue
		}
		if idx := strings.LastIndex(path, "."); idx >= 0 {
			explicit[path[idx+1:]] = path
		}
	}
	return explicit, wildcards
}
