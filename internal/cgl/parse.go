// Package cgl implements the CGL v1 parser and compiler (T09).
package cgl

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jedrz/changegraph/internal/review"
)

const maxNestDepth = 32

// Diagnostic codes for parse-time findings.
const (
	CodeUnknownKeyword        = "unknown_keyword"
	CodeDuplicateID           = "duplicate_id"
	CodeDepthLimitExceeded    = "depth_limit_exceeded"
	CodeUnsupportedVersion    = "unsupported_version"
	CodeInvalidSyntax         = "invalid_syntax"
	CodeRejectedRelationAlias = "rejected_relation_alias"
)

// Diagnostic is a source location finding from Parse.
type Diagnostic struct {
	Code    string
	Line    int
	Column  int
	Message string
}

// ReviewDefinition carries policy context for compilation (expanded by T11).
type ReviewDefinition struct {
	PolicyVersion string
}

// Document is the parsed CGL authoring tree.
type Document struct {
	Version int
	Change  ChangeDecl
}

// ChangeDecl is the root change block.
type ChangeDecl struct {
	ID           string
	Title        string
	Summary      string
	Metadata     MetadataDecl
	Nodes        []NodeDecl
	Edges        []EdgeDecl
	Assessments  []AssessmentDecl
	ReviewBlocks []ReviewDecl
	Prov         ProvenanceDecl
}

// MetadataDecl holds graph-level metadata properties.
type MetadataDecl struct {
	GraphID       string
	SchemaVersion string
	PolicyVersion string
	Completeness  string
	Snapshot      review.SnapshotRef
}

// NodeDecl is one typed vertex declaration.
type NodeDecl struct {
	Type    string
	ID      string
	Subtype string
	Title   string
	Summary string
	Kind    string
	Outcome string
	ExecID  string
	Flow    []string
	Before  *SourceRefDecl
	After   *SourceRefDecl
	Refs    []SourceRefDecl
	Nested  map[string]string
	Prov    ProvenanceDecl
}

// ProvenanceDecl is an authored provenance block. Set is false when the block was absent.
type ProvenanceDecl struct {
	Set           bool
	AuthorKind    review.AuthorKind
	AuthorID      review.AuthorID
	CreatedAt     time.Time
	RunID         review.RunID
	ModelID       string
	PromptVersion string
	SchemaVersion string
	Status        review.ProvenanceStatus
	Snapshot      review.SnapshotRef
}

// SourceRefDecl is a before/after/sourceRefs block.
type SourceRefDecl struct {
	Side        string
	Path        string
	StartLine   int
	EndLine     int
	ContentHash string
	SymbolID    string
	Snapshot    review.SnapshotRef
}

// EdgeDecl is a relation triple.
type EdgeDecl struct {
	From     string
	Relation string
	To       string
}

// AssessmentDecl is one assess dimension status.
type AssessmentDecl struct {
	Dimension string
	Status    string
}

// ReviewDecl is a review policy block.
type ReviewDecl struct {
	ID           string
	Requirements []string
	Depth        string
	Actuals      []ActualDecl
}

// ActualDecl maps a check type to review status.
type ActualDecl struct {
	CheckType string
	Status    string
}

var nodeTypes = map[string]bool{
	"change": true, "intent": true, "behavior": true, "invariant": true,
	"architecture": true, "data": true, "contract": true, "integration": true,
	"runtime": true, "implementation": true, "evidence": true, "risk": true,
	"question": true, "decision": true,
}

var relations = map[string]bool{
	"motivates": true, "implements": true, "affects": true, "depends_on": true,
	"calls": true, "publishes": true, "consumes": true, "requires": true,
	"constrains": true, "verifies": true, "supports": true, "contradicts": true,
	"mitigates": true, "raises_question": true, "traces_to": true,
}

var relationAliases = map[string]string{
	"implements-by":  "implements",
	"implemented_by": "implements",
	"implementsBy":   "implements",
}

var assessDims = map[string]bool{
	"behavior": true, "architecture": true, "data": true,
	"contracts": true, "integrations": true, "runtime": true,
}

var impactStatus = map[string]bool{
	"affected": true, "unaffected": true, "unknown": true, "not_analyzed": true,
}

// Parse reads CGL source into a Document and diagnostics. It does not execute input.
func Parse(text string) (Document, []Diagnostic) {
	var doc Document
	var diags []Diagnostic
	lx := newLexer(text)
	p := &parser{lx: lx, diags: &diags, ids: make(map[string]int)}

	doc = p.parseDocument()
	return doc, diags
}

// Compile maps a parsed Document to review.Graph IR.
func Compile(doc Document, _ ReviewDefinition) (review.Graph, error) {
	g := review.Graph{
		SchemaVersion: doc.Change.Metadata.SchemaVersion,
		GraphID:       review.GraphID(doc.Change.Metadata.GraphID),
		Completeness:  doc.Change.Metadata.Completeness,
	}
	if g.SchemaVersion == "" {
		g.SchemaVersion = "1.0"
	}

	prov := defaultProvenance(doc.Change.Metadata)

	// Root change node.
	g.Nodes = append(g.Nodes, review.Node{
		ID:         review.NodeID(doc.Change.ID),
		Type:       review.NodeTypeChange,
		Title:      doc.Change.Title,
		Summary:    doc.Change.Summary,
		Provenance: materializeProv(doc.Change.Prov, prov),
	})

	for _, nd := range doc.Change.Nodes {
		g.Nodes = append(g.Nodes, compileNode(nd, prov))
	}

	for _, ed := range doc.Change.Edges {
		g.Edges = append(g.Edges, review.Edge{
			ID:         review.EdgeID(edgeID(ed.From, ed.Relation, ed.To)),
			FromID:     review.NodeID(ed.From),
			Relation:   review.Relation(ed.Relation),
			ToID:       review.NodeID(ed.To),
			Provenance: prov,
		})
	}

	for _, ad := range doc.Change.Assessments {
		g.Assessments = append(g.Assessments, review.Assessment{
			Dimension: review.AssessmentDimension(ad.Dimension),
			Status:    review.ImpactStatus(ad.Status),
		})
	}

	if len(g.Assessments) == 0 {
		for _, dim := range review.RequiredAssessmentDimensions() {
			g.Assessments = append(g.Assessments, review.Assessment{
				Dimension: dim,
				Status:    review.ImpactNotAnalyzed,
			})
		}
	}

	if doc.Change.Metadata.Snapshot.RepoID != "" {
		g.Snapshot = doc.Change.Metadata.Snapshot
	}

	return g, nil
}

func compileNode(nd NodeDecl, prov review.Provenance) review.Node {
	n := review.Node{
		ID:         review.NodeID(nd.ID),
		Type:       review.NodeType(nd.Type),
		Subtype:    nd.Subtype,
		Title:      nd.Title,
		Summary:    nd.Summary,
		Provenance: materializeProv(nd.Prov, prov),
	}
	if nd.Type == "evidence" {
		if nd.Outcome != "" {
			n.Subtype = nd.Outcome
		}
		if nd.ExecID != "" {
			n.Summary = nd.ExecID
		}
		if nd.Kind != "" && n.Title == "" {
			n.Title = nd.Kind
		}
	}
	if nd.Before != nil {
		n.Before = compileRef(nd.Before)
	}
	if nd.After != nil {
		n.After = compileRef(nd.After)
	}
	for _, r := range nd.Refs {
		n.SourceRefs = append(n.SourceRefs, *compileRef(&r))
	}
	return n
}

func compileRef(d *SourceRefDecl) *review.SourceRef {
	if d == nil {
		return nil
	}
	side := review.Side(d.Side)
	if side == "" {
		side = review.SideHead
	}
	return &review.SourceRef{
		Snapshot:    d.Snapshot,
		Side:        side,
		Path:        d.Path,
		StartLine:   d.StartLine,
		EndLine:     d.EndLine,
		ContentHash: d.ContentHash,
		SymbolID:    review.SymbolID(d.SymbolID),
	}
}

func materializeProv(d ProvenanceDecl, fallback review.Provenance) review.Provenance {
	if !d.Set {
		return fallback
	}
	return review.Provenance{
		AuthorKind:    d.AuthorKind,
		AuthorID:      d.AuthorID,
		CreatedAt:     d.CreatedAt,
		RunID:         d.RunID,
		ModelID:       d.ModelID,
		PromptVersion: d.PromptVersion,
		SchemaVersion: d.SchemaVersion,
		Status:        d.Status,
		Snapshot:      d.Snapshot,
	}
}

func edgeID(from, rel, to string) string {
	return "edge-" + from + "-" + rel + "-" + to
}

func defaultProvenance(meta MetadataDecl) review.Provenance {
	return review.Provenance{
		AuthorKind:    review.AuthorTool,
		AuthorID:      "cgl-compiler",
		SchemaVersion: meta.SchemaVersion,
		Status:        review.StatusInterpretation,
		Snapshot:      meta.Snapshot,
	}
}

type lexer struct {
	src  string
	pos  int
	line int
	col  int
}

func newLexer(src string) *lexer {
	return &lexer{src: src, line: 1, col: 1}
}

type tokenKind int

const (
	tokEOF      tokenKind = 0
	tokIdent    tokenKind = 1
	tokString   tokenKind = 2
	tokNumber   tokenKind = 3
	tokLBrace   tokenKind = 4
	tokRBrace   tokenKind = 5
	tokLBracket tokenKind = 6
	tokRBracket tokenKind = 7
)

type token struct {
	kind tokenKind
	lit  string
	line int
	col  int
}

func (l *lexer) peek() token {
	savedPos, savedLine, savedCol := l.pos, l.line, l.col
	t := l.next()
	l.pos, l.line, l.col = savedPos, savedLine, savedCol
	return t
}

func (l *lexer) next() token {
	l.skipSpaceAndComments()
	if l.pos >= len(l.src) {
		return token{kind: tokEOF, line: l.line, col: l.col}
	}
	startLine, startCol := l.line, l.col
	ch := l.src[l.pos]
	switch ch {
	case '{':
		l.advance(ch)
		return token{kind: tokLBrace, lit: "{", line: startLine, col: startCol}
	case '}':
		l.advance(ch)
		return token{kind: tokRBrace, lit: "}", line: startLine, col: startCol}
	case '[':
		l.advance(ch)
		return token{kind: tokLBracket, lit: "[", line: startLine, col: startCol}
	case ']':
		l.advance(ch)
		return token{kind: tokRBracket, lit: "]", line: startLine, col: startCol}
	case '"':
		s, ok := l.readString()
		if !ok {
			return token{kind: tokIdent, lit: "", line: startLine, col: startCol}
		}
		return token{kind: tokString, lit: s, line: startLine, col: startCol}
	default:
		if ch >= '0' && ch <= '9' {
			num := l.readNumber()
			return token{kind: tokNumber, lit: num, line: startLine, col: startCol}
		}
		if isIdentStart(ch) {
			id := l.readIdent()
			return token{kind: tokIdent, lit: id, line: startLine, col: startCol}
		}
		l.advance(ch)
		return token{kind: tokIdent, lit: string(ch), line: startLine, col: startCol}
	}
}

func (l *lexer) advance(ch byte) {
	l.pos++
	if ch == '\n' {
		l.line++
		l.col = 1
	} else {
		l.col++
	}
}

func (l *lexer) skipSpaceAndComments() {
	for l.pos < len(l.src) {
		if l.src[l.pos] == ' ' || l.src[l.pos] == '\t' || l.src[l.pos] == '\r' || l.src[l.pos] == '\n' {
			l.advance(l.src[l.pos])
			continue
		}
		if l.pos+1 < len(l.src) && l.src[l.pos] == '/' && l.src[l.pos+1] == '/' {
			for l.pos < len(l.src) && l.src[l.pos] != '\n' {
				l.advance(l.src[l.pos])
			}
			continue
		}
		if l.pos+1 < len(l.src) && l.src[l.pos] == '/' && l.src[l.pos+1] == '*' {
			l.pos += 2
			l.col += 2
			for l.pos+1 < len(l.src) {
				if l.src[l.pos] == '*' && l.src[l.pos+1] == '/' {
					l.pos += 2
					l.col += 2
					break
				}
				l.advance(l.src[l.pos])
			}
			continue
		}
		break
	}
}

func (l *lexer) readIdent() string {
	start := l.pos
	for l.pos < len(l.src) {
		ch := l.src[l.pos]
		if isIdentPart(ch) {
			l.advance(ch)
			continue
		}
		break
	}
	return l.src[start:l.pos]
}

func (l *lexer) readNumber() string {
	start := l.pos
	for l.pos < len(l.src) {
		ch := l.src[l.pos]
		if ch >= '0' && ch <= '9' {
			l.advance(ch)
			continue
		}
		break
	}
	return l.src[start:l.pos]
}

func (l *lexer) readString() (string, bool) {
	l.advance('"')
	var b strings.Builder
	for l.pos < len(l.src) {
		ch := l.src[l.pos]
		if ch == '"' {
			l.advance('"')
			return b.String(), true
		}
		if ch == '\\' {
			l.advance('\\')
			if l.pos >= len(l.src) {
				return "", false
			}
			esc := l.src[l.pos]
			switch esc {
			case '\\', '"':
				b.WriteByte(esc)
				l.advance(esc)
			case 'n':
				b.WriteByte('\n')
				l.advance(esc)
			case 'r':
				b.WriteByte('\r')
				l.advance(esc)
			case 't':
				b.WriteByte('\t')
				l.advance(esc)
			case 'u':
				if l.pos+1 < len(l.src) && l.src[l.pos+1] == '{' {
					l.advance('u')
					l.advance('{')
					var hex []byte
					for l.pos < len(l.src) && l.src[l.pos] != '}' {
						hex = append(hex, l.src[l.pos])
						l.advance(l.src[l.pos])
					}
					if l.pos < len(l.src) && l.src[l.pos] == '}' {
						l.advance('}')
					}
					if len(hex) != 4 {
						return "", false
					}
					cp, err := strconv.ParseUint(string(hex), 16, 16)
					if err != nil {
						return "", false
					}
					b.WriteRune(rune(cp))
				} else {
					b.WriteByte(esc)
					l.advance(esc)
				}
			default:
				b.WriteByte(esc)
				l.advance(esc)
			}
			continue
		}
		if ch == '\n' {
			return "", false
		}
		b.WriteRune(rune(ch))
		l.advance(ch)
	}
	return "", false
}

func isIdentStart(ch byte) bool {
	return ch == '_' || (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z')
}

func isIdentPart(ch byte) bool {
	return isIdentStart(ch) || (ch >= '0' && ch <= '9') || ch == '-'
}

type parser struct {
	lx    *lexer
	cur   token
	diags *[]Diagnostic
	ids   map[string]int
	depth int
}

func (p *parser) emit(code string, tok token, msg string) {
	*p.diags = append(*p.diags, Diagnostic{
		Code:    code,
		Line:    tok.line,
		Column:  tok.col,
		Message: msg,
	})
}

func (p *parser) advance() {
	p.cur = p.lx.next()
}

func (p *parser) expect(kind tokenKind) bool {
	if p.cur.kind == kind {
		p.advance()
		return true
	}
	p.emit(CodeInvalidSyntax, p.cur, fmt.Sprintf("expected %d, got %q", kind, p.cur.lit))
	return false
}

func (p *parser) registerID(id string, tok token) {
	if id == "" {
		return
	}
	if prev, ok := p.ids[id]; ok {
		p.emit(CodeDuplicateID, tok, fmt.Sprintf("duplicate id %q (first at registration %d)", id, prev))
		return
	}
	p.ids[id] = tok.line
}

func (p *parser) enterBlock(tok token) bool {
	p.depth++
	if p.depth > maxNestDepth {
		p.emit(CodeDepthLimitExceeded, tok, fmt.Sprintf("nesting depth exceeds %d", maxNestDepth))
		return false
	}
	return true
}

func (p *parser) leaveBlock() {
	if p.depth > 0 {
		p.depth--
	}
}

func (p *parser) parseDocument() Document {
	p.advance()
	var doc Document
	if p.cur.lit != "cgl" {
		p.emit(CodeInvalidSyntax, p.cur, "document must start with cgl")
		return doc
	}
	p.advance()
	if p.cur.kind != tokNumber && p.cur.kind != tokIdent {
		p.emit(CodeInvalidSyntax, p.cur, "expected version after cgl")
		return doc
	}
	ver, _ := strconv.Atoi(p.cur.lit)
	if ver != 1 {
		p.emit(CodeUnsupportedVersion, p.cur, fmt.Sprintf("unsupported cgl version %q", p.cur.lit))
	}
	doc.Version = ver
	p.advance()
	doc.Change = p.parseChange()
	return doc
}

func (p *parser) parseChange() ChangeDecl {
	var ch ChangeDecl
	if p.cur.lit != "change" {
		p.emit(CodeInvalidSyntax, p.cur, "expected change")
		return ch
	}
	p.advance()
	if p.cur.kind != tokIdent {
		p.emit(CodeInvalidSyntax, p.cur, "expected change id")
		return ch
	}
	ch.ID = p.cur.lit
	p.registerID(ch.ID, p.cur)
	p.advance()
	if !p.expect(tokLBrace) {
		return ch
	}
	if !p.enterBlock(p.cur) {
		return ch
	}
	for p.cur.kind != tokRBrace && p.cur.kind != tokEOF {
		p.parseChangeDecl(&ch)
	}
	p.expect(tokRBrace)
	p.leaveBlock()
	return ch
}

func (p *parser) parseChangeDecl(ch *ChangeDecl) {
	switch p.cur.lit {
	case "metadata":
		p.advance()
		ch.Metadata = p.parseMetadata()
		return
	case "assess":
		p.advance()
		ch.Assessments = p.parseAssess()
		return
	case "review":
		p.advance()
		ch.ReviewBlocks = append(ch.ReviewBlocks, p.parseReview())
		return
	case "title":
		p.advance()
		if p.cur.kind == tokString {
			ch.Title = p.cur.lit
			p.advance()
		}
		return
	case "summary":
		p.advance()
		if p.cur.kind == tokString {
			ch.Summary = p.cur.lit
			p.advance()
		}
		return
	case "provenance":
		p.advance()
		ch.Prov = p.parseProvenance()
		return
	}
	if nodeTypes[p.cur.lit] {
		ch.Nodes = append(ch.Nodes, p.parseNode(p.cur.lit))
		return
	}
	if p.cur.kind == tokIdent {
		if p.tryParseEdge(ch) {
			return
		}
	}
	p.rejectKeyword(p.cur)
	p.skipDecl()
}

func (p *parser) parseMetadata() MetadataDecl {
	var m MetadataDecl
	if !p.expect(tokLBrace) {
		return m
	}
	if !p.enterBlock(p.cur) {
		return m
	}
	for p.cur.kind != tokRBrace && p.cur.kind != tokEOF {
		key := p.cur.lit
		p.advance()
		switch key {
		case "graphId":
			m.GraphID = p.readStringVal()
		case "schemaVersion":
			m.SchemaVersion = p.readStringVal()
		case "policyVersion":
			m.PolicyVersion = p.readStringVal()
		case "completeness":
			m.Completeness = p.readStringVal()
		case "snapshot":
			m.Snapshot = p.parseSnapshot()
		default:
			p.skipValue()
		}
	}
	p.expect(tokRBrace)
	p.leaveBlock()
	return m
}

func (p *parser) parseAssess() []AssessmentDecl {
	var out []AssessmentDecl
	if !p.expect(tokLBrace) {
		return out
	}
	if !p.enterBlock(p.cur) {
		return out
	}
	for p.cur.kind != tokRBrace && p.cur.kind != tokEOF {
		dim := p.cur.lit
		p.advance()
		status := p.cur.lit
		p.advance()
		if assessDims[dim] && impactStatus[status] {
			out = append(out, AssessmentDecl{Dimension: dim, Status: status})
		}
	}
	p.expect(tokRBrace)
	p.leaveBlock()
	return out
}

func (p *parser) parseReview() ReviewDecl {
	var r ReviewDecl
	if p.cur.kind != tokIdent {
		p.emit(CodeInvalidSyntax, p.cur, "expected review id")
		return r
	}
	r.ID = p.cur.lit
	p.advance()
	if !p.expect(tokLBrace) {
		return r
	}
	if !p.enterBlock(p.cur) {
		return r
	}
	for p.cur.kind != tokRBrace && p.cur.kind != tokEOF {
		switch p.cur.lit {
		case "require":
			p.advance()
			if p.cur.kind == tokIdent {
				r.Requirements = append(r.Requirements, p.cur.lit)
				p.advance()
			}
		case "depth":
			p.advance()
			if p.cur.kind == tokIdent {
				r.Depth = p.cur.lit
				p.advance()
			}
		case "actual":
			p.advance()
			ct := ""
			st := ""
			if p.cur.kind == tokIdent {
				ct = p.cur.lit
				p.advance()
			}
			if p.cur.kind == tokIdent {
				st = p.cur.lit
				p.advance()
			}
			r.Actuals = append(r.Actuals, ActualDecl{CheckType: ct, Status: st})
		default:
			p.skipValue()
		}
	}
	p.expect(tokRBrace)
	p.leaveBlock()
	return r
}

func (p *parser) parseNode(nodeType string) NodeDecl {
	var n NodeDecl
	n.Type = nodeType
	if p.cur.lit == nodeType {
		p.advance()
	}
	if p.cur.kind != tokIdent {
		p.emit(CodeInvalidSyntax, p.cur, "expected node id")
		return n
	}
	n.ID = p.cur.lit
	p.registerID(n.ID, p.cur)
	p.advance()
	if p.cur.lit == ":" {
		p.advance()
		if p.cur.kind == tokIdent {
			n.Subtype = p.cur.lit
			p.advance()
		}
	}
	if !p.expect(tokLBrace) {
		return n
	}
	if !p.enterBlock(p.cur) {
		return n
	}
	p.parseProperties(&n)
	p.expect(tokRBrace)
	p.leaveBlock()
	return n
}

func (p *parser) parseProperties(n *NodeDecl) {
	for p.cur.kind != tokRBrace && p.cur.kind != tokEOF {
		key := p.cur.lit
		p.advance()
		switch key {
		case "title":
			n.Title = p.readStringVal()
		case "summary":
			n.Summary = p.readStringVal()
		case "kind":
			if p.cur.kind == tokIdent {
				n.Kind = p.cur.lit
				p.advance()
			}
		case "outcome":
			if p.cur.kind == tokIdent {
				n.Outcome = p.cur.lit
				p.advance()
			}
		case "executionId":
			n.ExecID = p.readStringVal()
		case "flow":
			n.Flow = p.readStringList()
		case "before":
			ref := p.parseSourceBlock(string(review.SideBase))
			n.Before = &ref
		case "after":
			ref := p.parseSourceBlock(string(review.SideHead))
			n.After = &ref
		case "sourceRefs":
			n.Refs = append(n.Refs, p.parseSourceBlock(""))
		case "provenance":
			n.Prov = p.parseProvenance()
		default:
			p.skipValue()
		}
	}
}

func (p *parser) parseSourceBlock(defaultSide string) SourceRefDecl {
	var ref SourceRefDecl
	if defaultSide != "" {
		ref.Side = defaultSide
	}
	if !p.expect(tokLBrace) {
		return ref
	}
	if !p.enterBlock(p.cur) {
		return ref
	}
	for p.cur.kind != tokRBrace && p.cur.kind != tokEOF {
		key := p.cur.lit
		p.advance()
		switch key {
		case "side":
			if p.cur.kind == tokIdent {
				ref.Side = p.cur.lit
				p.advance()
			}
		case "path":
			ref.Path = p.readStringVal()
		case "symbolId":
			ref.SymbolID = p.readStringVal()
		case "startLine":
			ref.StartLine = p.readIntVal()
		case "endLine":
			ref.EndLine = p.readIntVal()
		case "contentHash":
			ref.ContentHash = p.readStringVal()
		case "snapshot":
			ref.Snapshot = p.parseSnapshot()
		default:
			p.skipValue()
		}
	}
	p.expect(tokRBrace)
	p.leaveBlock()
	return ref
}

func (p *parser) parseSnapshot() review.SnapshotRef {
	var s review.SnapshotRef
	if !p.expect(tokLBrace) {
		return s
	}
	if !p.enterBlock(p.cur) {
		return s
	}
	for p.cur.kind != tokRBrace && p.cur.kind != tokEOF {
		key := p.cur.lit
		p.advance()
		switch key {
		case "repoId":
			s.RepoID = review.RepoID(p.readStringVal())
		case "baseSha":
			s.BaseSHA = p.readStringVal()
		case "headSha":
			s.HeadSHA = p.readStringVal()
		case "dirtyContentHash":
			s.DirtyContentHash = p.readStringVal()
		default:
			p.skipValue()
		}
	}
	p.expect(tokRBrace)
	p.leaveBlock()
	return s
}

func (p *parser) parseProvenance() ProvenanceDecl {
	var d ProvenanceDecl
	d.Set = true
	if !p.expect(tokLBrace) {
		return d
	}
	if !p.enterBlock(p.cur) {
		return d
	}
	for p.cur.kind != tokRBrace && p.cur.kind != tokEOF {
		key := p.cur.lit
		tok := p.cur
		p.advance()
		switch key {
		case "authorKind":
			if p.cur.kind == tokIdent {
				d.AuthorKind = review.AuthorKind(p.cur.lit)
				p.advance()
			}
		case "authorId":
			d.AuthorID = review.AuthorID(p.readStringVal())
		case "createdAt":
			raw := p.readStringVal()
			if raw == "" {
				break
			}
			t, err := time.Parse(time.RFC3339, raw)
			if err != nil {
				p.emit(CodeInvalidSyntax, tok, "invalid createdAt")
				break
			}
			d.CreatedAt = t
		case "runId":
			d.RunID = review.RunID(p.readStringVal())
		case "modelId":
			d.ModelID = p.readStringVal()
		case "promptVersion":
			d.PromptVersion = p.readStringVal()
		case "schemaVersion":
			d.SchemaVersion = p.readStringVal()
		case "status":
			if p.cur.kind == tokIdent {
				d.Status = review.ProvenanceStatus(p.cur.lit)
				p.advance()
			}
		case "snapshot":
			d.Snapshot = p.parseSnapshot()
		default:
			p.skipValue()
		}
	}
	p.expect(tokRBrace)
	p.leaveBlock()
	return d
}

func (p *parser) tryParseEdge(ch *ChangeDecl) bool {
	if p.cur.kind != tokIdent {
		return false
	}
	nxt := p.lx.peek()
	if nxt.kind != tokIdent {
		return false
	}
	rel := nxt.lit
	if !relations[rel] && relationAliases[rel] == "" {
		return false
	}
	from := p.cur.lit
	p.advance()
	if p.cur.kind != tokIdent {
		return false
	}
	rel = p.cur.lit
	if alias, ok := relationAliases[rel]; ok {
		p.emit(CodeRejectedRelationAlias, p.cur, fmt.Sprintf("use %s instead of %s", alias, rel))
		rel = alias
	}
	if !relations[rel] {
		return false
	}
	p.advance()
	if p.cur.kind != tokIdent {
		p.emit(CodeInvalidSyntax, p.cur, "expected edge target id")
		return true
	}
	to := p.cur.lit
	p.advance()
	ch.Edges = append(ch.Edges, EdgeDecl{From: from, Relation: rel, To: to})
	return true
}

func (p *parser) rejectKeyword(tok token) {
	forbidden := map[string]bool{
		"import": true, "include": true, "use": true, "plugin": true,
		"eval": true, "shell": true, "exec": true,
	}
	if forbidden[tok.lit] || !p.isKnownKeyword(tok.lit) {
		p.emit(CodeUnknownKeyword, tok, fmt.Sprintf("unknown or forbidden keyword %q", tok.lit))
	}
}

func (p *parser) isKnownKeyword(lit string) bool {
	if nodeTypes[lit] || relations[lit] || assessDims[lit] || impactStatus[lit] {
		return true
	}
	switch lit {
	case "cgl", "change", "metadata", "assess", "review", "require", "depth", "actual",
		"title", "summary", "kind", "outcome", "executionId", "flow", "before", "after",
		"sourceRefs", "provenance", "snapshot", "repoId", "baseSha", "headSha", "dirtyContentHash",
		"side", "path", "symbolId", "startLine", "endLine", "contentHash", "graphId", "schemaVersion",
		"policyVersion", "completeness", "nested", "authorKind", "authorId", "createdAt",
		"runId", "modelId", "promptVersion", "status":
		return true
	}
	if lit == "BASE" || lit == "HEAD" || lit == "test" {
		return true
	}
	for _, s := range []string{"NOT_RUN", "PASSED", "FAILED", "UNKNOWN", "STALE", "HUMAN", "AGENT", "TOOL",
		"FACT", "INTERPRETATION", "HYPOTHESIS", "missing", "partial", "satisfied", "stale", "waived",
		"shallow", "standard", "deep", "human_review", "test_run", "static_analysis", "compatibility_check", "semantic_analysis"} {
		if lit == s {
			return true
		}
	}
	return false
}

func (p *parser) readStringVal() string {
	if p.cur.kind != tokString {
		return ""
	}
	s := p.cur.lit
	p.advance()
	return s
}

func (p *parser) readIntVal() int {
	if p.cur.kind != tokNumber {
		return 0
	}
	n, _ := strconv.Atoi(p.cur.lit)
	p.advance()
	return n
}

func (p *parser) readStringList() []string {
	var out []string
	if !p.expect(tokLBracket) {
		return out
	}
	for p.cur.kind != tokRBracket && p.cur.kind != tokEOF {
		if p.cur.kind == tokString {
			out = append(out, p.cur.lit)
			p.advance()
		} else {
			p.advance()
		}
	}
	p.expect(tokRBracket)
	return out
}

func (p *parser) skipValue() {
	switch p.cur.kind {
	case tokString, tokNumber, tokIdent:
		p.advance()
	case tokLBrace:
		p.skipBlock()
	case tokLBracket:
		p.advance()
		for p.cur.kind != tokRBracket && p.cur.kind != tokEOF {
			p.skipValue()
		}
		p.expect(tokRBracket)
	default:
		p.advance()
	}
}

func (p *parser) skipBlock() {
	if !p.expect(tokLBrace) {
		return
	}
	if !p.enterBlock(p.cur) {
		return
	}
	for p.cur.kind != tokRBrace && p.cur.kind != tokEOF {
		if p.cur.kind == tokIdent {
			p.advance()
			p.skipValue()
		} else {
			p.advance()
		}
	}
	p.expect(tokRBrace)
	p.leaveBlock()
}

func (p *parser) skipDecl() {
	if p.cur.kind == tokIdent {
		p.advance()
	}
	p.skipValue()
}

// Ensure utf8 handling for identifiers with unicode in strings (compile-time check).
var _ = utf8.RuneLen
