//go:build cgo

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/jedrz/changegraph/internal/adapters/sqlite"
	"github.com/jedrz/changegraph/internal/analysis"
	"github.com/jedrz/changegraph/internal/cli"
	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
	"github.com/jedrz/changegraph/internal/source/git"
	"github.com/jedrz/changegraph/internal/source/java"
	"github.com/jedrz/changegraph/internal/walk"
)

type authorResult struct {
	Base       string `json:"base"`
	Head       string `json:"head"`
	Nodes      int    `json:"nodes"`
	Files      int    `json:"files"`
	Annotation string `json:"annotation"`
	Version    int64  `json:"version"`
}

func authorReview(ctx context.Context, repo, stateDir, sessionID, base, head string, client analysis.ModelClient, maxTokens int) (authorResult, error) {
	if err := ctx.Err(); err != nil {
		return authorResult{}, err
	}
	if strings.TrimSpace(repo) == "" {
		repo = "."
	}
	absRepo, err := filepath.Abs(repo)
	if err != nil {
		return authorResult{}, err
	}
	report, catalog, err := indexSnapshot(ctx, repo, base, head)
	if err != nil {
		return authorResult{}, err
	}
	indexed, ids, err := indexedFiles(ctx, absRepo, catalog, report.Committed)
	if err != nil {
		return authorResult{}, &cli.Error{
			Exit:            cli.ExitFailed,
			Code:            "INDEX",
			Description:     err.Error(),
			SuggestedAction: "check the repository and the base and head revisions",
		}
	}
	snap := review.SnapshotRef{}
	if catalog != nil {
		snap = catalog.Snapshot
	}
	if snap.BaseSHA == "" {
		snap.BaseSHA = report.Base
	}
	if snap.HeadSHA == "" {
		snap.HeadSHA = report.Head
	}
	snap.RepoID = review.RepoID(absRepo)
	graph := walk.BaseGraph(snap, indexed)

	store, err := sqlite.Open(ctx, filepath.Join(stateDir, sessionsDBName))
	if err != nil {
		return authorResult{}, &cli.Error{
			Exit:            cli.ExitFailed,
			Code:            "STATE",
			Description:     err.Error(),
			SuggestedAction: "retry agent after the local worker releases the session database",
		}
	}
	defer store.Close()
	svc := engine.NewSessionService(store, nil)
	if err := walk.Install(ctx, svc, engine.SessionID(sessionID), graph); err != nil {
		return authorResult{}, &cli.Error{
			Exit:            cli.ExitFailed,
			Code:            "SESSION",
			Description:     err.Error(),
			SuggestedAction: "run changegraph analyze, then agent",
		}
	}

	model := os.Getenv(envModel)
	if model == "" {
		model = "unconfigured"
	}
	annotated, status, annErr := walk.Annotate(ctx, client, model, graph, indexed, ids, maxTokens)
	if annErr != nil && status == "" {
		status = annErr.Error()
	}
	stored := graph
	persist := context.WithoutCancel(ctx)
	if !(annErr != nil && !graphHasNode(annotated, "ch")) {
		if err := walk.Install(persist, svc, engine.SessionID(sessionID), annotated); err != nil {
			status = err.Error()
		} else {
			stored = annotated
		}
	}
	var version int64
	agg, err := store.Load(persist, engine.SessionID(sessionID))
	if err == nil {
		version = int64(agg.Version)
		_ = writeStoredSnapshot(stateDir, agg.Version, snap)
	}
	return authorResult{
		Base:       snap.BaseSHA,
		Head:       snap.HeadSHA,
		Nodes:      len(stored.Nodes),
		Files:      len(indexed),
		Annotation: status,
		Version:    version,
	}, nil
}

func graphHasNode(g review.Graph, id string) bool {
	want := review.NodeID(id)
	for _, n := range g.Nodes {
		if n.ID == want {
			return true
		}
	}
	return false
}

func indexedFiles(ctx context.Context, repo string, cat *java.Catalog, committed []string) ([]walk.Indexed, map[string]string, error) {
	if cat == nil {
		return nil, map[string]string{}, nil
	}
	seen := map[string]struct{}{}
	var paths []string
	for _, path := range committed {
		if !isJava(path) {
			continue
		}
		if _, ok := seen[path]; ok {
			continue
		}
		seen[path] = struct{}{}
		paths = append(paths, path)
	}
	sort.Strings(paths)
	if len(paths) == 0 {
		return nil, map[string]string{}, nil
	}
	reader, err := git.Open(repo, source.ChangeSet{Snapshot: cat.Snapshot})
	if err != nil {
		return nil, nil, err
	}
	names := map[string][]string{}
	for _, sym := range cat.Symbols() {
		if sym.Name == "" {
			continue
		}
		if _, ok := seen[sym.Path]; !ok {
			continue
		}
		names[sym.Path] = append(names[sym.Path], sym.Name)
	}
	out := make([]walk.Indexed, 0, len(paths))
	ids := map[string]string{}
	for _, path := range paths {
		before, err := commitSide(ctx, reader, review.SideBase, path)
		if err != nil {
			return nil, nil, err
		}
		after, err := commitSide(ctx, reader, review.SideHead, path)
		if err != nil {
			return nil, nil, err
		}
		if before == nil && after == nil {
			continue
		}
		out = append(out, walk.Indexed{Path: path, Before: before, After: after, Symbols: names[path]})
		ids[path] = fmt.Sprintf("f%d", len(out))
	}
	return out, ids, nil
}

func commitSide(ctx context.Context, reader *git.Reader, side review.Side, path string) (*walk.SideText, error) {
	body, err := reader.Read(ctx, side, path)
	if err != nil {
		if errors.Is(err, source.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	sum := sha256.Sum256(body)
	return &walk.SideText{Hash: hex.EncodeToString(sum[:]), Text: string(body)}, nil
}

func writeStoredSnapshot(dir string, version engine.Version, snap review.SnapshotRef) error {
	path := filepath.Join(dir, cliSessionFile)
	body, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var saved map[string]any
	if err := json.Unmarshal(body, &saved); err != nil {
		return nil
	}
	saved["version"] = version
	saved["snapshot"] = snap
	out, err := json.Marshal(saved)
	if err != nil {
		return &cli.Error{Exit: cli.ExitFailed, Code: "STATE", Description: "local session file could not be updated", SuggestedAction: "retry agent"}
	}
	if err := os.WriteFile(path, out, 0o600); err != nil {
		return &cli.Error{Exit: cli.ExitFailed, Code: "STATE", Description: "local session file could not be updated", SuggestedAction: "retry agent"}
	}
	return nil
}

func groundChange(g review.Graph) review.Graph {
	var ref *review.SourceRef
	for _, n := range g.Nodes {
		if n.After != nil {
			copy := *n.After
			ref = &copy
			break
		}
		if n.Before != nil {
			copy := *n.Before
			ref = &copy
			break
		}
	}
	if ref == nil {
		return g
	}
	for i := range g.Nodes {
		n := &g.Nodes[i]
		if n.Type != review.NodeTypeChange || n.Before != nil || n.After != nil || len(n.SourceRefs) != 0 {
			continue
		}
		n.SourceRefs = []review.SourceRef{*ref}
	}
	return g
}

type indexedSides struct {
	path string
	base *java.IndexedFile
	head *java.IndexedFile
}

func writeReviewCGL(cat *java.Catalog) string {
	snap := cat.Snapshot
	byPath := map[string]*indexedSides{}
	var paths []string
	for _, file := range cat.Files() {
		side := byPath[file.Path]
		if side == nil {
			side = &indexedSides{path: file.Path}
			byPath[file.Path] = side
			paths = append(paths, file.Path)
		}
		saved := file
		switch file.Side {
		case review.SideBase:
			side.base = &saved
		default:
			side.head = &saved
		}
	}
	sort.Strings(paths)

	var b strings.Builder
	b.WriteString("cgl 1\n")
	b.WriteString("change ch {\n")
	writeProp(&b, "  ", "title", "Indexed Java change")
	writeProp(&b, "  ", "summary", fmt.Sprintf("%d Java files between %s and %s", len(paths), snap.BaseSHA, snap.HeadSHA))
	b.WriteString("  metadata {\n")
	writeProp(&b, "    ", "graphId", "g-indexed")
	writeProp(&b, "    ", "schemaVersion", "1.0")
	writeProp(&b, "    ", "completeness", "partial")
	writeSnapshot(&b, "    ", snap)
	b.WriteString("  }\n")

	fileID := map[string]string{}
	for i, path := range paths {
		id := fmt.Sprintf("f%d", i+1)
		fileID[path] = id
		side := byPath[path]
		fmt.Fprintf(&b, "  behavior %s {\n", id)
		writeProp(&b, "    ", "title", path)
		writeProp(&b, "    ", "summary", symbolSummary(cat, path))
		if side.base != nil {
			b.WriteString("    before ")
			writeRef(&b, "    ", snap, *side.base, 0, 0, "")
		}
		if side.head != nil {
			b.WriteString("    after ")
			writeRef(&b, "    ", snap, *side.head, 0, 0, "")
		}
		b.WriteString("  }\n")
	}

	types := typeSymbols(cat)
	for i, sym := range types {
		id := fmt.Sprintf("t%d", i+1)
		fmt.Fprintf(&b, "  architecture %s {\n", id)
		writeProp(&b, "    ", "title", sym.Name)
		writeProp(&b, "    ", "summary", sym.Path)
		file := fileFor(byPath[sym.Path], sym.Side)
		if file != nil {
			if sym.Side == review.SideBase {
				b.WriteString("    before ")
			} else {
				b.WriteString("    after ")
			}
			writeRef(&b, "    ", snap, *file, sym.StartLine, sym.EndLine, string(sym.ID))
		}
		b.WriteString("  }\n")
	}

	b.WriteString("  assess {\n")
	for _, dim := range review.RequiredAssessmentDimensions() {
		fmt.Fprintf(&b, "    %s not_analyzed\n", dim)
	}
	b.WriteString("  }\n")
	for _, path := range paths {
		fmt.Fprintf(&b, "  %s implements ch\n", fileID[path])
	}
	for i, sym := range types {
		if id := fileID[sym.Path]; id != "" {
			fmt.Fprintf(&b, "  t%d implements %s\n", i+1, id)
		}
	}
	b.WriteString("}\n")
	return b.String()
}

func fileFor(side *indexedSides, want review.Side) *java.IndexedFile {
	if side == nil {
		return nil
	}
	if want == review.SideBase && side.base != nil {
		return side.base
	}
	if side.head != nil {
		return side.head
	}
	return side.base
}

func typeSymbols(cat *java.Catalog) []java.Symbol {
	type key struct {
		path string
		name string
	}
	chosen := map[key]java.Symbol{}
	var order []key
	for _, sym := range cat.Symbols() {
		if sym.Kind != java.SymbolKindType || sym.Name == "" || sym.Path == "" {
			continue
		}
		k := key{path: sym.Path, name: sym.Name}
		prev, ok := chosen[k]
		if ok && prev.Side == review.SideHead {
			continue
		}
		if !ok {
			order = append(order, k)
		}
		chosen[k] = sym
	}
	out := make([]java.Symbol, 0, len(order))
	for _, k := range order {
		out = append(out, chosen[k])
	}
	return out
}

func symbolSummary(cat *java.Catalog, path string) string {
	var names []string
	seen := map[string]struct{}{}
	for _, sym := range cat.Symbols() {
		if sym.Path != path {
			continue
		}
		if sym.Kind != java.SymbolKindType && sym.Kind != java.SymbolKindMethod {
			continue
		}
		name := sym.Name
		if sym.Signature != "" && sym.Kind == java.SymbolKindMethod {
			name = sym.Signature
		}
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		names = append(names, name)
		if len(names) == 12 {
			break
		}
	}
	if len(names) == 0 {
		return "Java file in the indexed range"
	}
	return strings.Join(names, ", ")
}

func writeProp(b *strings.Builder, indent, key, value string) {
	if value == "" {
		return
	}
	b.WriteString(indent + key + " " + quoteDSL(value) + "\n")
}

func writeSnapshot(b *strings.Builder, indent string, snap review.SnapshotRef) {
	b.WriteString(indent + "snapshot {\n")
	writeProp(b, indent+"  ", "repoId", string(snap.RepoID))
	writeProp(b, indent+"  ", "baseSha", snap.BaseSHA)
	writeProp(b, indent+"  ", "headSha", snap.HeadSHA)
	writeProp(b, indent+"  ", "dirtyContentHash", snap.DirtyContentHash)
	b.WriteString(indent + "}\n")
}

func writeRef(b *strings.Builder, indent string, snap review.SnapshotRef, file java.IndexedFile, start, end int, symbolID string) {
	b.WriteString("{\n")
	fmt.Fprintf(b, "%s  side %s\n", indent, file.Side)
	writeProp(b, indent+"  ", "path", file.Path)
	writeProp(b, indent+"  ", "symbolId", symbolID)
	if start != 0 {
		fmt.Fprintf(b, "%s  startLine %d\n", indent, start)
	}
	if end != 0 {
		fmt.Fprintf(b, "%s  endLine %d\n", indent, end)
	}
	writeProp(b, indent+"  ", "contentHash", file.ContentHash)
	writeSnapshot(b, indent+"  ", snap)
	fmt.Fprintf(b, "%s}\n", indent)
}

func quoteDSL(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\', '"':
			b.WriteByte('\\')
			b.WriteRune(r)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 || r > 0x7e {
				fmt.Fprintf(&b, `\u{%04X}`, r)
				continue
			}
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}
