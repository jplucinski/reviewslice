package presentation

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/jedrz/changegraph/internal/cgl"
	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
)

const (
	// ExportVersion is the report envelope version written into every export.
	ExportVersion = 1

	redactedPlaceholder = "[REDACTED]"
)

// ReportFormat selects the export encoding.
type ReportFormat string

const (
	FormatMarkdown ReportFormat = "markdown"
	FormatJSON     ReportFormat = "json"
	FormatCGL      ReportFormat = "cgl"
)

// ErrUnknownFormat means ReportOptions.Format is not markdown, json, or cgl.
var ErrUnknownFormat = errors.New("unknown report format")

// ReportOptions controls encoding, timestamp omission, and extra redaction canaries.
type ReportOptions struct {
	Format         ReportFormat
	OmitTimestamps bool
	CanarySecrets  []string
	ProofBundle    *ProofBundle
}

var (
	secretSK     = regexp.MustCompile(`(?i)sk-[a-z0-9]{8,}`)
	secretBearer = regexp.MustCompile(`(?i)bearer\s+[a-z0-9._\-]{8,}`)
)

// RenderReport writes one deterministic Markdown, JSON, or CGL export.
// The same graph, coverage, and options always produce the same bytes.
// OmitTimestamps drops provenance createdAt. Matched secrets are replaced
// with [REDACTED] before escaping. Unsupported schema majors are rejected
// without writing a rewritten document.
func RenderReport(w io.Writer, graph review.Graph, coverage engine.CoverageReport, opts ReportOptions) error {
	if w == nil {
		return fmt.Errorf("writer is required")
	}
	if err := supportedSchema(graph.SchemaVersion); err != nil {
		return err
	}
	switch opts.Format {
	case FormatMarkdown, FormatJSON, FormatCGL:
	default:
		return ErrUnknownFormat
	}

	g := prepareGraph(graph, opts)
	cov := prepareCoverage(coverage, opts.CanarySecrets)

	var (
		text string
		err  error
	)
	switch opts.Format {
	case FormatMarkdown:
		text = renderMarkdown(g, cov)
	case FormatJSON:
		text, err = renderJSON(g, cov, opts.ProofBundle)
	case FormatCGL:
		text, err = renderCGL(g, cov)
	default:
		return ErrUnknownFormat
	}
	if err != nil {
		return err
	}
	_, err = io.WriteString(w, text)
	return err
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

func prepareGraph(g review.Graph, opts ReportOptions) review.Graph {
	out := cloneGraph(g)
	redactGraph(&out, opts.CanarySecrets)
	if opts.OmitTimestamps {
		zeroTimestamps(&out)
	}
	sortGraph(&out)
	return out
}

func prepareCoverage(c engine.CoverageReport, canaries []string) engine.CoverageReport {
	out := cloneCoverage(c)
	return redactCoverage(out, canaries)
}

func cloneGraph(g review.Graph) review.Graph {
	out := g
	out.Nodes = make([]review.Node, len(g.Nodes))
	for i := range g.Nodes {
		n := g.Nodes[i]
		if n.Before != nil {
			b := *n.Before
			n.Before = &b
		}
		if n.After != nil {
			a := *n.After
			n.After = &a
		}
		n.SourceRefs = append([]review.SourceRef(nil), n.SourceRefs...)
		out.Nodes[i] = n
	}
	out.Edges = append([]review.Edge(nil), g.Edges...)
	out.Assessments = make([]review.Assessment, len(g.Assessments))
	for i := range g.Assessments {
		a := g.Assessments[i]
		a.SourceRefs = append([]review.SourceRef(nil), g.Assessments[i].SourceRefs...)
		out.Assessments[i] = a
	}
	return out
}

func cloneCoverage(c engine.CoverageReport) engine.CoverageReport {
	if c.StrictPercent != nil {
		pct := *c.StrictPercent
		c.StrictPercent = &pct
	}
	if c.ByDimension != nil {
		next := make(map[review.AssessmentDimension]engine.CoverageBreakdown, len(c.ByDimension))
		for k, v := range c.ByDimension {
			next[k] = v
		}
		c.ByDimension = next
	}
	if c.ByCheckType != nil {
		next := make(map[string]engine.CoverageBreakdown, len(c.ByCheckType))
		for k, v := range c.ByCheckType {
			next[k] = v
		}
		c.ByCheckType = next
	}
	return c
}

func redactGraph(g *review.Graph, canaries []string) {
	redactSnapshot(&g.Snapshot, canaries)
	for i := range g.Nodes {
		n := &g.Nodes[i]
		n.Title = redactText(n.Title, canaries)
		n.Summary = redactText(n.Summary, canaries)
		n.Subtype = redactText(n.Subtype, canaries)
		if n.Before != nil {
			redactRef(n.Before, canaries)
		}
		if n.After != nil {
			redactRef(n.After, canaries)
		}
		for j := range n.SourceRefs {
			redactRef(&n.SourceRefs[j], canaries)
		}
		redactProvenance(&n.Provenance, canaries)
	}
	for i := range g.Edges {
		redactProvenance(&g.Edges[i].Provenance, canaries)
	}
	for i := range g.Assessments {
		a := &g.Assessments[i]
		a.Rationale = redactText(a.Rationale, canaries)
		for j := range a.SourceRefs {
			redactRef(&a.SourceRefs[j], canaries)
		}
	}
}

func redactCoverage(c engine.CoverageReport, canaries []string) engine.CoverageReport {
	c.PolicyVersion = redactText(c.PolicyVersion, canaries)
	c.StrictCoverageLabel = redactText(c.StrictCoverageLabel, canaries)
	c.DeepestLevel = redactText(c.DeepestLevel, canaries)
	redactSnapshot(&c.Snapshot, canaries)
	if c.ByCheckType != nil {
		next := make(map[string]engine.CoverageBreakdown, len(c.ByCheckType))
		for k, v := range c.ByCheckType {
			next[redactText(k, canaries)] = v
		}
		c.ByCheckType = next
	}
	return c
}

func redactProvenance(p *review.Provenance, canaries []string) {
	p.AuthorID = review.AuthorID(redactText(string(p.AuthorID), canaries))
	p.RunID = review.RunID(redactText(string(p.RunID), canaries))
	p.ModelID = redactText(p.ModelID, canaries)
	p.PromptVersion = redactText(p.PromptVersion, canaries)
	redactSnapshot(&p.Snapshot, canaries)
}

func redactRef(r *review.SourceRef, canaries []string) {
	r.Path = redactText(r.Path, canaries)
	r.SymbolID = review.SymbolID(redactText(string(r.SymbolID), canaries))
	r.ContentHash = redactText(r.ContentHash, canaries)
	redactSnapshot(&r.Snapshot, canaries)
}

func redactSnapshot(s *review.SnapshotRef, canaries []string) {
	s.RepoID = review.RepoID(redactText(string(s.RepoID), canaries))
	s.BaseSHA = redactText(s.BaseSHA, canaries)
	s.HeadSHA = redactText(s.HeadSHA, canaries)
	s.DirtyContentHash = redactText(s.DirtyContentHash, canaries)
}

func redactText(s string, canaries []string) string {
	if s == "" {
		return s
	}
	out := s
	for _, c := range canaries {
		if c == "" {
			continue
		}
		out = strings.ReplaceAll(out, c, redactedPlaceholder)
	}
	out = secretSK.ReplaceAllString(out, redactedPlaceholder)
	out = secretBearer.ReplaceAllString(out, redactedPlaceholder)
	return out
}

func zeroTimestamps(g *review.Graph) {
	for i := range g.Nodes {
		g.Nodes[i].Provenance.CreatedAt = time.Time{}
	}
	for i := range g.Edges {
		g.Edges[i].Provenance.CreatedAt = time.Time{}
	}
}

func sortGraph(g *review.Graph) {
	sort.Slice(g.Nodes, func(i, j int) bool {
		if g.Nodes[i].ID != g.Nodes[j].ID {
			return g.Nodes[i].ID < g.Nodes[j].ID
		}
		if g.Nodes[i].Title != g.Nodes[j].Title {
			return g.Nodes[i].Title < g.Nodes[j].Title
		}
		return g.Nodes[i].Summary < g.Nodes[j].Summary
	})
	sort.Slice(g.Edges, func(i, j int) bool {
		if g.Edges[i].FromID != g.Edges[j].FromID {
			return g.Edges[i].FromID < g.Edges[j].FromID
		}
		if g.Edges[i].Relation != g.Edges[j].Relation {
			return g.Edges[i].Relation < g.Edges[j].Relation
		}
		if g.Edges[i].ToID != g.Edges[j].ToID {
			return g.Edges[i].ToID < g.Edges[j].ToID
		}
		return g.Edges[i].ID < g.Edges[j].ID
	})
	sort.Slice(g.Assessments, func(i, j int) bool {
		ri, rj := dimRank(g.Assessments[i].Dimension), dimRank(g.Assessments[j].Dimension)
		if ri != rj {
			return ri < rj
		}
		if g.Assessments[i].Dimension != g.Assessments[j].Dimension {
			return g.Assessments[i].Dimension < g.Assessments[j].Dimension
		}
		if g.Assessments[i].Status != g.Assessments[j].Status {
			return g.Assessments[i].Status < g.Assessments[j].Status
		}
		return g.Assessments[i].Rationale < g.Assessments[j].Rationale
	})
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

func createdAtValue(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func gapLines(g review.Graph, cov engine.CoverageReport) []string {
	out := []string{}
	if cov.Missing > 0 {
		out = append(out, fmt.Sprintf("missing:%d", cov.Missing))
	}
	if cov.Partial > 0 {
		out = append(out, fmt.Sprintf("partial:%d", cov.Partial))
	}
	if cov.Stale > 0 {
		out = append(out, fmt.Sprintf("stale:%d", cov.Stale))
	}
	if cov.UnknownApplicability > 0 {
		out = append(out, fmt.Sprintf("unknown:%d", cov.UnknownApplicability))
	}
	for _, a := range g.Assessments {
		if a.Status == review.ImpactUnknown || a.Status == review.ImpactNotAnalyzed {
			out = append(out, string(a.Dimension)+":"+string(a.Status))
		}
	}
	if g.Completeness != "" && g.Completeness != "complete" {
		out = append(out, "completeness:"+g.Completeness)
	}
	return out
}

func waiverNodes(g review.Graph) []review.Node {
	out := []review.Node{}
	for _, n := range g.Nodes {
		if n.Type == review.NodeTypeDecision && (n.Subtype == "waived" || n.Subtype == "waiver") {
			out = append(out, n)
		}
	}
	return out
}

func nodesOfType(g review.Graph, typ review.NodeType) []review.Node {
	out := []review.Node{}
	for _, n := range g.Nodes {
		if n.Type == typ {
			out = append(out, n)
		}
	}
	return out
}

func renderMarkdown(g review.Graph, cov engine.CoverageReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "exportVersion: %d\n", ExportVersion)
	b.WriteString("format: markdown\n")
	fmt.Fprintf(&b, "schemaVersion: %s\n", escapeMD(g.SchemaVersion))
	fmt.Fprintf(&b, "graphId: %s\n", escapeMD(string(g.GraphID)))
	fmt.Fprintf(&b, "policyVersion: %s\n", escapeMD(cov.PolicyVersion))
	if g.Completeness != "" {
		fmt.Fprintf(&b, "completeness: %s\n", escapeMD(g.Completeness))
	}
	writeSnapshotLines(&b, "snapshot", g.Snapshot)
	writeSnapshotLines(&b, "coverageSnapshot", cov.Snapshot)

	b.WriteString("\n## before/after\n")
	for _, n := range g.Nodes {
		writeProjection(&b, n.ID, "before", n.Before)
		writeProjection(&b, n.ID, "after", n.After)
	}

	b.WriteString("\n## questions\n")
	for _, n := range nodesOfType(g, review.NodeTypeQuestion) {
		fmt.Fprintf(&b, "- %s status=%s title=%s\n", escapeMD(string(n.ID)), escapeMD(string(n.Provenance.Status)), escapeMD(n.Title))
	}

	b.WriteString("\n## gaps\n")
	for _, gap := range gapLines(g, cov) {
		fmt.Fprintf(&b, "- %s\n", escapeMD(gap))
	}

	b.WriteString("\n## waiver\n")
	fmt.Fprintf(&b, "count: %d\n", cov.Waived)
	for _, n := range waiverNodes(g) {
		fmt.Fprintf(&b, "- %s status=%s summary=%s\n", escapeMD(string(n.ID)), escapeMD(n.Subtype), escapeMD(n.Summary))
	}

	b.WriteString("\n## evidence\n")
	for _, n := range nodesOfType(g, review.NodeTypeEvidence) {
		fmt.Fprintf(&b, "- %s subtype=%s title=%s\n", escapeMD(string(n.ID)), escapeMD(n.Subtype), escapeMD(n.Title))
	}

	b.WriteString("\n## nodes\n")
	for _, n := range g.Nodes {
		writeNodeLine(&b, n)
	}

	b.WriteString("\n## edges\n")
	for _, e := range g.Edges {
		fmt.Fprintf(&b, "- %s %s %s", escapeMD(string(e.FromID)), escapeMD(string(e.Relation)), escapeMD(string(e.ToID)))
		if created := createdAtValue(e.Provenance.CreatedAt); created != "" {
			fmt.Fprintf(&b, " createdAt=%s", escapeMD(created))
		}
		if e.Provenance.Status != "" {
			fmt.Fprintf(&b, " status=%s", escapeMD(string(e.Provenance.Status)))
		}
		b.WriteByte('\n')
	}

	b.WriteString("\n## assessments\n")
	for _, a := range g.Assessments {
		fmt.Fprintf(&b, "- %s status=%s", escapeMD(string(a.Dimension)), escapeMD(string(a.Status)))
		if a.Rationale != "" {
			fmt.Fprintf(&b, " rationale=%s", escapeMD(a.Rationale))
		}
		b.WriteByte('\n')
	}

	writeCoverageMarkdown(&b, cov)
	return b.String()
}

func writeSnapshotLines(b *strings.Builder, prefix string, s review.SnapshotRef) {
	fmt.Fprintf(b, "%sRepo: %s\n", prefix, escapeMD(string(s.RepoID)))
	fmt.Fprintf(b, "%sBase: %s\n", prefix, escapeMD(s.BaseSHA))
	fmt.Fprintf(b, "%sHead: %s\n", prefix, escapeMD(s.HeadSHA))
	if s.DirtyContentHash != "" {
		fmt.Fprintf(b, "%sDirty: %s\n", prefix, escapeMD(s.DirtyContentHash))
	}
}

func writeProjection(b *strings.Builder, id review.NodeID, label string, ref *review.SourceRef) {
	if ref == nil {
		return
	}
	fmt.Fprintf(b, "- %s %s side=%s path=%s", escapeMD(string(id)), label, escapeMD(string(ref.Side)), escapeMD(ref.Path))
	if ref.SymbolID != "" {
		fmt.Fprintf(b, " symbol=%s", escapeMD(string(ref.SymbolID)))
	}
	if ref.StartLine != 0 {
		fmt.Fprintf(b, " start=%d", ref.StartLine)
	}
	if ref.EndLine != 0 {
		fmt.Fprintf(b, " end=%d", ref.EndLine)
	}
	if ref.ContentHash != "" {
		fmt.Fprintf(b, " hash=%s", escapeMD(ref.ContentHash))
	}
	b.WriteByte('\n')
}

func writeNodeLine(b *strings.Builder, n review.Node) {
	fmt.Fprintf(b, "- %s type=%s", escapeMD(string(n.ID)), escapeMD(string(n.Type)))
	if n.Subtype != "" {
		fmt.Fprintf(b, " subtype=%s", escapeMD(n.Subtype))
	}
	if n.Title != "" {
		fmt.Fprintf(b, " title=%s", escapeMD(n.Title))
	}
	if n.Summary != "" {
		fmt.Fprintf(b, " summary=%s", escapeMD(n.Summary))
	}
	if created := createdAtValue(n.Provenance.CreatedAt); created != "" {
		fmt.Fprintf(b, " createdAt=%s", escapeMD(created))
	}
	if n.Provenance.Status != "" {
		fmt.Fprintf(b, " status=%s", escapeMD(string(n.Provenance.Status)))
	}
	b.WriteByte('\n')
}

func writeCoverageMarkdown(b *strings.Builder, cov engine.CoverageReport) {
	b.WriteString("\n## coverage\n")
	fmt.Fprintf(b, "denominator: %d\n", cov.Denominator)
	fmt.Fprintf(b, "satisfied: %d\n", cov.Satisfied)
	fmt.Fprintf(b, "partial: %d\n", cov.Partial)
	fmt.Fprintf(b, "missing: %d\n", cov.Missing)
	fmt.Fprintf(b, "stale: %d\n", cov.Stale)
	fmt.Fprintf(b, "waived: %d\n", cov.Waived)
	fmt.Fprintf(b, "unknownApplicability: %d\n", cov.UnknownApplicability)
	if cov.StrictCoverageLabel != "" {
		fmt.Fprintf(b, "strict: %s\n", escapeMD(cov.StrictCoverageLabel))
	}
	fmt.Fprintf(b, "readinessOk: %t\n", cov.ReadinessOK)
	fmt.Fprintf(b, "visitedDistinct: %d\n", cov.VisitedDistinct)
	if cov.DeepestLevel != "" {
		fmt.Fprintf(b, "deepestLevel: %s\n", escapeMD(cov.DeepestLevel))
	}
	b.WriteString("highRisk: ")
	writeBreakdownInline(b, cov.HighRisk)
	b.WriteByte('\n')
	b.WriteString("byDimension:\n")
	for _, dim := range sortedDimKeys(cov.ByDimension) {
		fmt.Fprintf(b, "- %s ", escapeMD(string(dim)))
		writeBreakdownInline(b, cov.ByDimension[dim])
		b.WriteByte('\n')
	}
	b.WriteString("byCheckType:\n")
	for _, name := range sortedCheckKeys(cov.ByCheckType) {
		fmt.Fprintf(b, "- %s ", escapeMD(name))
		writeBreakdownInline(b, cov.ByCheckType[name])
		b.WriteByte('\n')
	}
}

func writeBreakdownInline(b *strings.Builder, item engine.CoverageBreakdown) {
	fmt.Fprintf(b, "denominator=%d satisfied=%d partial=%d missing=%d stale=%d waived=%d",
		item.Denominator, item.Satisfied, item.Partial, item.Missing, item.Stale, item.Waived)
}

func escapeMD(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '\\', '"', '<', '>', '`':
			b.WriteByte('\\')
			b.WriteRune(r)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func renderJSON(g review.Graph, cov engine.CoverageReport, bundle *ProofBundle) (string, error) {
	doc := reportDoc{
		ExportVersion: ExportVersion,
		Format:        string(FormatJSON),
		SchemaVersion: g.SchemaVersion,
		GraphID:       string(g.GraphID),
		PolicyVersion: cov.PolicyVersion,
		Completeness:  g.Completeness,
		Snapshot:      snapshotToDoc(g.Snapshot),
		BeforeAfter:   []projectionDoc{},
		Questions:     []questionDoc{},
		Gaps:          gapLines(g, cov),
		Waiver: waiverDoc{
			Count:   cov.Waived,
			Records: []waiverRecordDoc{},
		},
		Evidence:    []evidenceDoc{},
		Nodes:       []nodeDoc{},
		Edges:       []edgeDoc{},
		Assessments: []assessmentDoc{},
		Coverage:    coverageToDoc(cov),
		ProofBundle: bundle,
	}
	for _, n := range g.Nodes {
		if n.Before == nil && n.After == nil {
			continue
		}
		item := projectionDoc{NodeID: string(n.ID)}
		if n.Before != nil {
			src := sourceToDoc(*n.Before)
			item.Before = &src
		}
		if n.After != nil {
			src := sourceToDoc(*n.After)
			item.After = &src
		}
		doc.BeforeAfter = append(doc.BeforeAfter, item)
	}
	for _, n := range nodesOfType(g, review.NodeTypeQuestion) {
		doc.Questions = append(doc.Questions, questionDoc{
			ID:      string(n.ID),
			Title:   n.Title,
			Status:  string(n.Provenance.Status),
			Summary: n.Summary,
		})
	}
	for _, n := range waiverNodes(g) {
		doc.Waiver.Records = append(doc.Waiver.Records, waiverRecordDoc{
			ID:      string(n.ID),
			Status:  n.Subtype,
			Summary: n.Summary,
		})
	}
	for _, n := range nodesOfType(g, review.NodeTypeEvidence) {
		doc.Evidence = append(doc.Evidence, evidenceDoc{
			ID:      string(n.ID),
			Subtype: n.Subtype,
			Title:   n.Title,
		})
	}
	for _, n := range g.Nodes {
		doc.Nodes = append(doc.Nodes, nodeToDoc(n))
	}
	for _, e := range g.Edges {
		doc.Edges = append(doc.Edges, edgeDoc{
			ID:         string(e.ID),
			FromID:     string(e.FromID),
			Relation:   string(e.Relation),
			ToID:       string(e.ToID),
			Provenance: provenanceToDoc(e.Provenance),
		})
	}
	for _, a := range g.Assessments {
		doc.Assessments = append(doc.Assessments, assessmentDoc{
			Dimension: string(a.Dimension),
			Status:    string(a.Status),
			Rationale: a.Rationale,
		})
	}

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(true)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return "", err
	}
	return buf.String(), nil
}

func renderCGL(g review.Graph, cov engine.CoverageReport) (string, error) {
	body, err := cgl.Format(g)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString(body)
	b.WriteString("report {\n")
	fmt.Fprintf(&b, "  exportVersion %d\n", ExportVersion)
	if err := writeQuoted(&b, "  ", "policyVersion", cov.PolicyVersion); err != nil {
		return "", err
	}
	if err := writeQuoted(&b, "  ", "headSha", g.Snapshot.HeadSHA); err != nil {
		return "", err
	}
	if err := writeQuoted(&b, "  ", "coverageHeadSha", cov.Snapshot.HeadSHA); err != nil {
		return "", err
	}
	for _, gap := range gapLines(g, cov) {
		if err := writeQuoted(&b, "  ", "gap", gap); err != nil {
			return "", err
		}
	}
	fmt.Fprintf(&b, "  waiverCount %d\n", cov.Waived)
	for _, n := range waiverNodes(g) {
		line := string(n.ID) + " status=" + n.Subtype + " summary=" + n.Summary
		if err := writeQuoted(&b, "  ", "waiver", line); err != nil {
			return "", err
		}
	}
	b.WriteString("}\n")
	return b.String(), nil
}

func writeQuoted(b *strings.Builder, indent, key, value string) error {
	quoted, err := quoteExport(value)
	if err != nil {
		return err
	}
	b.WriteString(indent + key + " " + quoted + "\n")
	return nil
}

func quoteExport(s string) (string, error) {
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

func sortedDimKeys(m map[review.AssessmentDimension]engine.CoverageBreakdown) []review.AssessmentDimension {
	keys := make([]review.AssessmentDimension, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		ri, rj := dimRank(keys[i]), dimRank(keys[j])
		if ri != rj {
			return ri < rj
		}
		return keys[i] < keys[j]
	})
	return keys
}

func sortedCheckKeys(m map[string]engine.CoverageBreakdown) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

type reportDoc struct {
	ExportVersion int             `json:"exportVersion"`
	Format        string          `json:"format"`
	SchemaVersion string          `json:"schemaVersion"`
	GraphID       string          `json:"graphId"`
	PolicyVersion string          `json:"policyVersion"`
	Completeness  string          `json:"completeness,omitempty"`
	Snapshot      snapshotDoc     `json:"snapshot"`
	BeforeAfter   []projectionDoc `json:"beforeAfter"`
	Questions     []questionDoc   `json:"questions"`
	Gaps          []string        `json:"gaps"`
	Waiver        waiverDoc       `json:"waiver"`
	Evidence      []evidenceDoc   `json:"evidence"`
	Nodes         []nodeDoc       `json:"nodes"`
	Edges         []edgeDoc       `json:"edges"`
	Assessments   []assessmentDoc `json:"assessments"`
	Coverage      coverageDoc     `json:"coverage"`
	ProofBundle   *ProofBundle    `json:"proofBundle,omitempty"`
}

type snapshotDoc struct {
	RepoID           string `json:"repoId"`
	BaseSHA          string `json:"baseSha"`
	HeadSHA          string `json:"headSha"`
	DirtyContentHash string `json:"dirtyContentHash,omitempty"`
}

type projectionDoc struct {
	NodeID string     `json:"nodeId"`
	Before *sourceDoc `json:"before,omitempty"`
	After  *sourceDoc `json:"after,omitempty"`
}

type sourceDoc struct {
	Side        string      `json:"side"`
	Path        string      `json:"path"`
	SymbolID    string      `json:"symbolId,omitempty"`
	StartLine   int         `json:"startLine,omitempty"`
	EndLine     int         `json:"endLine,omitempty"`
	ContentHash string      `json:"contentHash,omitempty"`
	Snapshot    snapshotDoc `json:"snapshot"`
}

type questionDoc struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Status  string `json:"status,omitempty"`
	Summary string `json:"summary,omitempty"`
}

type waiverDoc struct {
	Count   int               `json:"count"`
	Records []waiverRecordDoc `json:"records"`
}

type waiverRecordDoc struct {
	ID      string `json:"id"`
	Status  string `json:"status"`
	Summary string `json:"summary,omitempty"`
}

type evidenceDoc struct {
	ID      string `json:"id"`
	Subtype string `json:"subtype,omitempty"`
	Title   string `json:"title,omitempty"`
}

type nodeDoc struct {
	ID         string        `json:"id"`
	Type       string        `json:"type"`
	Subtype    string        `json:"subtype,omitempty"`
	Title      string        `json:"title,omitempty"`
	Summary    string        `json:"summary,omitempty"`
	Before     *sourceDoc    `json:"before,omitempty"`
	After      *sourceDoc    `json:"after,omitempty"`
	Provenance provenanceDoc `json:"provenance"`
}

type edgeDoc struct {
	ID         string        `json:"id"`
	FromID     string        `json:"fromId"`
	Relation   string        `json:"relation"`
	ToID       string        `json:"toId"`
	Provenance provenanceDoc `json:"provenance"`
}

type assessmentDoc struct {
	Dimension string `json:"dimension"`
	Status    string `json:"status"`
	Rationale string `json:"rationale,omitempty"`
}

type provenanceDoc struct {
	AuthorKind    string      `json:"authorKind,omitempty"`
	AuthorID      string      `json:"authorId,omitempty"`
	CreatedAt     string      `json:"createdAt,omitempty"`
	RunID         string      `json:"runId,omitempty"`
	ModelID       string      `json:"modelId,omitempty"`
	PromptVersion string      `json:"promptVersion,omitempty"`
	SchemaVersion string      `json:"schemaVersion,omitempty"`
	Status        string      `json:"status,omitempty"`
	Snapshot      snapshotDoc `json:"snapshot"`
}

type coverageDoc struct {
	Snapshot             snapshotDoc      `json:"snapshot"`
	Denominator          int              `json:"denominator"`
	Satisfied            int              `json:"satisfied"`
	Partial              int              `json:"partial"`
	Missing              int              `json:"missing"`
	Stale                int              `json:"stale"`
	Waived               int              `json:"waived"`
	UnknownApplicability int              `json:"unknownApplicability"`
	StrictPercent        *float64         `json:"strictPercent,omitempty"`
	StrictCoverageLabel  string           `json:"strictCoverageLabel,omitempty"`
	ReadinessOK          bool             `json:"readinessOk"`
	ByDimension          []breakdownDoc   `json:"byDimension"`
	ByCheckType          []checkBreakdown `json:"byCheckType"`
	HighRisk             breakdownDoc     `json:"highRisk"`
	VisitedDistinct      int              `json:"visitedDistinct"`
	DeepestLevel         string           `json:"deepestLevel,omitempty"`
}

type breakdownDoc struct {
	Dimension   string `json:"dimension,omitempty"`
	Denominator int    `json:"denominator"`
	Satisfied   int    `json:"satisfied"`
	Partial     int    `json:"partial"`
	Missing     int    `json:"missing"`
	Stale       int    `json:"stale"`
	Waived      int    `json:"waived"`
}

type checkBreakdown struct {
	CheckType   string `json:"checkType"`
	Denominator int    `json:"denominator"`
	Satisfied   int    `json:"satisfied"`
	Partial     int    `json:"partial"`
	Missing     int    `json:"missing"`
	Stale       int    `json:"stale"`
	Waived      int    `json:"waived"`
}

func snapshotToDoc(s review.SnapshotRef) snapshotDoc {
	return snapshotDoc{
		RepoID:           string(s.RepoID),
		BaseSHA:          s.BaseSHA,
		HeadSHA:          s.HeadSHA,
		DirtyContentHash: s.DirtyContentHash,
	}
}

func sourceToDoc(r review.SourceRef) sourceDoc {
	return sourceDoc{
		Side:        string(r.Side),
		Path:        r.Path,
		SymbolID:    string(r.SymbolID),
		StartLine:   r.StartLine,
		EndLine:     r.EndLine,
		ContentHash: r.ContentHash,
		Snapshot:    snapshotToDoc(r.Snapshot),
	}
}

func provenanceToDoc(p review.Provenance) provenanceDoc {
	return provenanceDoc{
		AuthorKind:    string(p.AuthorKind),
		AuthorID:      string(p.AuthorID),
		CreatedAt:     createdAtValue(p.CreatedAt),
		RunID:         string(p.RunID),
		ModelID:       p.ModelID,
		PromptVersion: p.PromptVersion,
		SchemaVersion: p.SchemaVersion,
		Status:        string(p.Status),
		Snapshot:      snapshotToDoc(p.Snapshot),
	}
}

func nodeToDoc(n review.Node) nodeDoc {
	doc := nodeDoc{
		ID:         string(n.ID),
		Type:       string(n.Type),
		Subtype:    n.Subtype,
		Title:      n.Title,
		Summary:    n.Summary,
		Provenance: provenanceToDoc(n.Provenance),
	}
	if n.Before != nil {
		src := sourceToDoc(*n.Before)
		doc.Before = &src
	}
	if n.After != nil {
		src := sourceToDoc(*n.After)
		doc.After = &src
	}
	return doc
}

func coverageToDoc(cov engine.CoverageReport) coverageDoc {
	doc := coverageDoc{
		Snapshot:             snapshotToDoc(cov.Snapshot),
		Denominator:          cov.Denominator,
		Satisfied:            cov.Satisfied,
		Partial:              cov.Partial,
		Missing:              cov.Missing,
		Stale:                cov.Stale,
		Waived:               cov.Waived,
		UnknownApplicability: cov.UnknownApplicability,
		StrictPercent:        cov.StrictPercent,
		StrictCoverageLabel:  cov.StrictCoverageLabel,
		ReadinessOK:          cov.ReadinessOK,
		ByDimension:          []breakdownDoc{},
		ByCheckType:          []checkBreakdown{},
		HighRisk: breakdownDoc{
			Denominator: cov.HighRisk.Denominator,
			Satisfied:   cov.HighRisk.Satisfied,
			Partial:     cov.HighRisk.Partial,
			Missing:     cov.HighRisk.Missing,
			Stale:       cov.HighRisk.Stale,
			Waived:      cov.HighRisk.Waived,
		},
		VisitedDistinct: cov.VisitedDistinct,
		DeepestLevel:    cov.DeepestLevel,
	}
	for _, dim := range sortedDimKeys(cov.ByDimension) {
		item := cov.ByDimension[dim]
		doc.ByDimension = append(doc.ByDimension, breakdownDoc{
			Dimension:   string(dim),
			Denominator: item.Denominator,
			Satisfied:   item.Satisfied,
			Partial:     item.Partial,
			Missing:     item.Missing,
			Stale:       item.Stale,
			Waived:      item.Waived,
		})
	}
	for _, name := range sortedCheckKeys(cov.ByCheckType) {
		item := cov.ByCheckType[name]
		doc.ByCheckType = append(doc.ByCheckType, checkBreakdown{
			CheckType:   name,
			Denominator: item.Denominator,
			Satisfied:   item.Satisfied,
			Partial:     item.Partial,
			Missing:     item.Missing,
			Stale:       item.Stale,
			Waived:      item.Waived,
		})
	}
	return doc
}
