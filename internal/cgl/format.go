package cgl

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jedrz/changegraph/internal/review"
)

// Format renders a review graph as CGL v1. The same graph always yields the
// same text. Schema majors other than the supported major are rejected and
// are not rewritten into the supported version.
func Format(g review.Graph) (string, error) {
	if err := supportedSchema(g.SchemaVersion); err != nil {
		return "", err
	}
	root, nodes, err := splitChange(g.Nodes)
	if err != nil {
		return "", err
	}
	if err := validateExport(root, nodes, g.Edges, g.Assessments); err != nil {
		return "", err
	}

	sort.Slice(nodes, func(i, j int) bool { return nodes[i].ID < nodes[j].ID })
	edges := append([]review.Edge(nil), g.Edges...)
	sort.Slice(edges, func(i, j int) bool {
		if edges[i].FromID != edges[j].FromID {
			return edges[i].FromID < edges[j].FromID
		}
		if edges[i].Relation != edges[j].Relation {
			return edges[i].Relation < edges[j].Relation
		}
		return edges[i].ToID < edges[j].ToID
	})
	assessments := append([]review.Assessment(nil), g.Assessments...)
	sort.Slice(assessments, func(i, j int) bool {
		ri, rj := dimRank(assessments[i].Dimension), dimRank(assessments[j].Dimension)
		if ri != rj {
			return ri < rj
		}
		if assessments[i].Dimension != assessments[j].Dimension {
			return assessments[i].Dimension < assessments[j].Dimension
		}
		return assessments[i].Status < assessments[j].Status
	})

	var b strings.Builder
	b.WriteString("cgl 1\n")
	fmt.Fprintf(&b, "change %s {\n", root.ID)
	if err := writeChangeBody(&b, g, root, nodes, edges, assessments); err != nil {
		return "", err
	}
	b.WriteString("}\n")
	return b.String(), nil
}

func supportedSchema(v string) error {
	major, err := schemaMajor(v)
	if err != nil || major != review.SupportedSchemaMajor {
		return &review.Error{Code: review.CodeUnsupportedSchema}
	}
	return nil
}

func schemaMajor(v string) (int, error) {
	head, _, _ := strings.Cut(v, ".")
	if head == "" {
		return 0, fmt.Errorf("empty schemaVersion")
	}
	n := 0
	for _, r := range head {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("invalid schemaVersion %q", v)
		}
		n = n*10 + int(r-'0')
	}
	return n, nil
}

func splitChange(nodes []review.Node) (review.Node, []review.Node, error) {
	var root *review.Node
	rest := make([]review.Node, 0, len(nodes))
	for i := range nodes {
		if nodes[i].Type != review.NodeTypeChange {
			rest = append(rest, nodes[i])
			continue
		}
		if root != nil {
			return review.Node{}, nil, &review.Error{Code: review.CodeInvalidInput}
		}
		n := nodes[i]
		root = &n
	}
	if root == nil {
		return review.Node{}, nil, &review.Error{Code: review.CodeInvalidInput}
	}
	return *root, rest, nil
}

func validateExport(root review.Node, nodes []review.Node, edges []review.Edge, assessments []review.Assessment) error {
	if !validIdent(string(root.ID)) {
		return &review.Error{Code: review.CodeInvalidInput}
	}
	for _, n := range nodes {
		if !validIdent(string(n.ID)) || !nodeTypes[string(n.Type)] || n.Type == review.NodeTypeChange {
			return &review.Error{Code: review.CodeInvalidInput}
		}
		if n.Subtype != "" && !validIdent(n.Subtype) {
			return &review.Error{Code: review.CodeInvalidInput}
		}
	}
	for _, e := range edges {
		if !validIdent(string(e.FromID)) || !validIdent(string(e.ToID)) || !relations[string(e.Relation)] {
			return &review.Error{Code: review.CodeInvalidInput}
		}
	}
	for _, a := range assessments {
		if !assessDims[string(a.Dimension)] || !impactStatus[string(a.Status)] {
			return &review.Error{Code: review.CodeInvalidInput}
		}
	}
	return nil
}

func validIdent(s string) bool {
	if s == "" || !isIdentStart(s[0]) {
		return false
	}
	for i := 1; i < len(s); i++ {
		if !isIdentPart(s[i]) {
			return false
		}
	}
	return true
}

func dimRank(d review.AssessmentDimension) int {
	req := review.RequiredAssessmentDimensions()
	for i, x := range req {
		if x == d {
			return i
		}
	}
	return len(req)
}

func writeChangeBody(b *strings.Builder, g review.Graph, root review.Node, nodes []review.Node, edges []review.Edge, assessments []review.Assessment) error {
	if err := writeStringProp(b, "  ", "title", root.Title); err != nil {
		return err
	}
	if err := writeStringProp(b, "  ", "summary", root.Summary); err != nil {
		return err
	}
	if err := writeProvenance(b, "  ", root.Provenance); err != nil {
		return err
	}
	b.WriteString("  metadata {\n")
	if err := writeStringProp(b, "    ", "graphId", string(g.GraphID)); err != nil {
		return err
	}
	if err := writeStringProp(b, "    ", "schemaVersion", g.SchemaVersion); err != nil {
		return err
	}
	if err := writeStringProp(b, "    ", "completeness", g.Completeness); err != nil {
		return err
	}
	if err := writeSnapshot(b, "    ", g.Snapshot); err != nil {
		return err
	}
	b.WriteString("  }\n")
	for _, n := range nodes {
		if err := writeNode(b, n); err != nil {
			return err
		}
	}
	if len(assessments) > 0 {
		b.WriteString("  assess {\n")
		for _, a := range assessments {
			fmt.Fprintf(b, "    %s %s\n", a.Dimension, a.Status)
		}
		b.WriteString("  }\n")
	}
	for _, e := range edges {
		fmt.Fprintf(b, "  %s %s %s\n", e.FromID, e.Relation, e.ToID)
	}
	return nil
}

func writeNode(b *strings.Builder, n review.Node) error {
	if n.Subtype != "" {
		fmt.Fprintf(b, "  %s %s : %s {\n", n.Type, n.ID, n.Subtype)
	} else {
		fmt.Fprintf(b, "  %s %s {\n", n.Type, n.ID)
	}
	if err := writeStringProp(b, "    ", "title", n.Title); err != nil {
		return err
	}
	if err := writeStringProp(b, "    ", "summary", n.Summary); err != nil {
		return err
	}
	if err := writeProvenance(b, "    ", n.Provenance); err != nil {
		return err
	}
	if n.Before != nil {
		b.WriteString("    before ")
		if err := writeSourceRef(b, "    ", *n.Before); err != nil {
			return err
		}
	}
	if n.After != nil {
		b.WriteString("    after ")
		if err := writeSourceRef(b, "    ", *n.After); err != nil {
			return err
		}
	}
	refs := append([]review.SourceRef(nil), n.SourceRefs...)
	sort.Slice(refs, func(i, j int) bool {
		if refs[i].Path != refs[j].Path {
			return refs[i].Path < refs[j].Path
		}
		if refs[i].StartLine != refs[j].StartLine {
			return refs[i].StartLine < refs[j].StartLine
		}
		return refs[i].ContentHash < refs[j].ContentHash
	})
	for _, ref := range refs {
		b.WriteString("    sourceRefs ")
		if err := writeSourceRef(b, "    ", ref); err != nil {
			return err
		}
	}
	b.WriteString("  }\n")
	return nil
}

func writeSourceRef(b *strings.Builder, indent string, ref review.SourceRef) error {
	b.WriteString("{\n")
	if ref.Side != "" {
		fmt.Fprintf(b, "%s  side %s\n", indent, ref.Side)
	}
	if err := writeStringProp(b, indent+"  ", "path", ref.Path); err != nil {
		return err
	}
	if err := writeStringProp(b, indent+"  ", "symbolId", string(ref.SymbolID)); err != nil {
		return err
	}
	if ref.StartLine != 0 {
		fmt.Fprintf(b, "%s  startLine %d\n", indent, ref.StartLine)
	}
	if ref.EndLine != 0 {
		fmt.Fprintf(b, "%s  endLine %d\n", indent, ref.EndLine)
	}
	if err := writeStringProp(b, indent+"  ", "contentHash", ref.ContentHash); err != nil {
		return err
	}
	if err := writeSnapshot(b, indent+"  ", ref.Snapshot); err != nil {
		return err
	}
	fmt.Fprintf(b, "%s}\n", indent)
	return nil
}

func writeProvenance(b *strings.Builder, indent string, p review.Provenance) error {
	if !provenanceSet(p) {
		return nil
	}
	b.WriteString(indent + "provenance {\n")
	inner := indent + "  "
	if p.AuthorKind != "" {
		fmt.Fprintf(b, "%sauthorKind %s\n", inner, p.AuthorKind)
	}
	if err := writeStringProp(b, inner, "authorId", string(p.AuthorID)); err != nil {
		return err
	}
	if !p.CreatedAt.IsZero() {
		if err := writeStringProp(b, inner, "createdAt", p.CreatedAt.UTC().Format(time.RFC3339)); err != nil {
			return err
		}
	}
	if err := writeStringProp(b, inner, "runId", string(p.RunID)); err != nil {
		return err
	}
	if err := writeStringProp(b, inner, "modelId", p.ModelID); err != nil {
		return err
	}
	if err := writeStringProp(b, inner, "promptVersion", p.PromptVersion); err != nil {
		return err
	}
	if err := writeStringProp(b, inner, "schemaVersion", p.SchemaVersion); err != nil {
		return err
	}
	if p.Status != "" {
		fmt.Fprintf(b, "%sstatus %s\n", inner, p.Status)
	}
	if err := writeSnapshot(b, inner, p.Snapshot); err != nil {
		return err
	}
	b.WriteString(indent + "}\n")
	return nil
}

func provenanceSet(p review.Provenance) bool {
	return p.AuthorKind != "" || p.AuthorID != "" || !p.CreatedAt.IsZero() ||
		p.RunID != "" || p.ModelID != "" || p.PromptVersion != "" ||
		p.SchemaVersion != "" || p.Status != "" || snapshotSet(p.Snapshot)
}

func snapshotSet(s review.SnapshotRef) bool {
	return s.RepoID != "" || s.BaseSHA != "" || s.HeadSHA != "" || s.DirtyContentHash != ""
}

func writeSnapshot(b *strings.Builder, indent string, s review.SnapshotRef) error {
	if s.RepoID == "" && s.BaseSHA == "" && s.HeadSHA == "" && s.DirtyContentHash == "" {
		return nil
	}
	b.WriteString(indent + "snapshot {\n")
	if err := writeStringProp(b, indent+"  ", "repoId", string(s.RepoID)); err != nil {
		return err
	}
	if err := writeStringProp(b, indent+"  ", "baseSha", s.BaseSHA); err != nil {
		return err
	}
	if err := writeStringProp(b, indent+"  ", "headSha", s.HeadSHA); err != nil {
		return err
	}
	if err := writeStringProp(b, indent+"  ", "dirtyContentHash", s.DirtyContentHash); err != nil {
		return err
	}
	b.WriteString(indent + "}\n")
	return nil
}

func writeStringProp(b *strings.Builder, indent, key, value string) error {
	if value == "" {
		return nil
	}
	quoted, err := quoteCGL(value)
	if err != nil {
		return err
	}
	b.WriteString(indent + key + " " + quoted + "\n")
	return nil
}

// quoteCGL escapes a CGL string. Non-ASCII and non-printable runes use \u{XXXX}
// because the v1 lexer decodes that form and rejects a raw newline inside quotes.
func quoteCGL(s string) (string, error) {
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
			if r < 0x20 || r == 0x7f || r > 0x7f {
				if r > 0xFFFF {
					return "", &review.Error{Code: review.CodeInvalidInput}
				}
				fmt.Fprintf(&b, `\u{%04X}`, r)
				continue
			}
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String(), nil
}
