// Package agent is the semantic read API for one review session.
// It pages overview, node, evidence, and coverage. It does not return the whole graph.
package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

const (
	// SchemaVersion is the envelope schema this service writes.
	SchemaVersion = "1.0"

	maxPageSize = 100

	codePageLimit         = "PAGE_LIMIT"
	codeUnsupported       = "UNSUPPORTED"
	codeUnsupportedSchema = "UNSUPPORTED_SCHEMA"
	codeHuman             = "HUMAN_ACTOR_REQUIRED"

	actionPage        = "request at most 100 items"
	actionUnsupported = "use a supported command or query"
	actionUpgrade     = "upgrade the client to the worker protocol"
	actionHuman       = "use the human credential to record this decision"
	actionWholeGraph  = "request overview, node, evidence, or coverage instead of the whole graph"

	toolOverview       = "get_overview"
	toolNode           = "get_node"
	toolEvidence       = "get_evidence"
	toolCoverage       = "get_coverage"
	toolGraph          = "get_graph"
	toolRecordDecision = "record_decision"
	toolRecordHuman    = "record_human_review"

	kindView     = "get_view"
	kindNode     = "get_node"
	kindEvidence = "get_evidence"
	kindCoverage = "get_coverage"
)

// ToolCall is one semantic request from an agent.
type ToolCall struct {
	Name          string
	SessionID     string
	CorrelationID string
	SchemaVersion string
	Lens          string
	FocusID       string
	NodeID        string
	EvidenceID    string
	Cursor        string
	Limit         int
}

// AgentPrincipal is the agent channel identity.
// A human decision is refused for this principal.
type AgentPrincipal struct {
	ID string
}

// Snapshot is the session's base and head identity.
type Snapshot struct {
	RepoID           string `json:"repoId"`
	BaseSHA          string `json:"baseSha"`
	HeadSHA          string `json:"headSha"`
	DirtyContentHash string `json:"dirtyContentHash,omitempty"`
}

// Pagination is the C8 cursor page. A cursor from another graph version is stale.
type Pagination struct {
	NextCursor string `json:"nextCursor,omitempty"`
	Limit      int    `json:"limit,omitempty"`
	HasMore    bool   `json:"hasMore,omitempty"`
}

// NextAction describes one engine command the caller can take next.
type NextAction struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// Entry is one row of a paged lens.
type Entry struct {
	ID         string `json:"id"`
	Type       string `json:"type"`
	Title      string `json:"title"`
	Provenance string `json:"provenance,omitempty"`
	Assessment string `json:"assessment,omitempty"`
}

// Ref points at one node without copying the graph.
type Ref struct {
	ID    string `json:"id"`
	Type  string `json:"type"`
	Title string `json:"title"`
}

// Overview is one lens page: roots, focus navigation, and allowed actions.
type Overview struct {
	Lens    string  `json:"lens,omitempty"`
	Entries []Entry `json:"entries,omitempty"`
	Roots   []Ref   `json:"roots,omitempty"`
	Parent  *Ref    `json:"parent,omitempty"`
	Current *Ref    `json:"current,omitempty"`
	Next    []Ref   `json:"next,omitempty"`
}

// Node is one graph node and its provenance status.
type Node struct {
	ID         string `json:"id"`
	Type       string `json:"type"`
	Title      string `json:"title"`
	Summary    string `json:"summary,omitempty"`
	Provenance string `json:"provenance,omitempty"`
}

// Side is one snapshot side of an evidence record.
type Side struct {
	Side        string `json:"side"`
	Path        string `json:"path"`
	ContentHash string `json:"contentHash"`
	Text        string `json:"text"`
}

// Evidence is one evidence record. Outcome keeps NOT_RUN, UNKNOWN, and STALE.
type Evidence struct {
	ID      string `json:"id"`
	Outcome string `json:"outcome"`
	Diff    string `json:"diff,omitempty"`
	Before  *Side  `json:"before,omitempty"`
	After   *Side  `json:"after,omitempty"`
}

// Coverage is the engine coverage report. Counts are not recomputed here.
type Coverage struct {
	StrictCoverageLabel string `json:"strictCoverageLabel,omitempty"`
	Denominator         int    `json:"denominator"`
	Satisfied           int    `json:"satisfied"`
	Partial             int    `json:"partial"`
	Missing             int    `json:"missing"`
	Stale               int    `json:"stale"`
	Waived              int    `json:"waived"`
	ReadinessOK         bool   `json:"readinessOk"`
	VisitedDistinct     int    `json:"visitedDistinct"`
}

// Data holds the one payload selected by the tool name.
type Data struct {
	Overview *Overview `json:"overview,omitempty"`
	Node     *Node     `json:"node,omitempty"`
	Evidence *Evidence `json:"evidence,omitempty"`
	Coverage *Coverage `json:"coverage,omitempty"`
}

// ToolResult is the versioned envelope for one tool call.
type ToolResult struct {
	SchemaVersion string       `json:"schemaVersion"`
	SessionID     string       `json:"sessionId"`
	GraphVersion  int64        `json:"graphVersion"`
	Snapshot      Snapshot     `json:"snapshot"`
	Data          Data         `json:"data"`
	Warnings      []string     `json:"warnings,omitempty"`
	Pagination    Pagination   `json:"pagination,omitempty"`
	NextActions   []NextAction `json:"nextActions,omitempty"`
	Text          string       `json:"text"`
}

// Error is a public failure. Code, retryable, and suggestedAction stay stable.
type Error struct {
	Code            string `json:"code"`
	Message         string `json:"message,omitempty"`
	Retryable       bool   `json:"retryable"`
	SuggestedAction string `json:"suggestedAction,omitempty"`
	CorrelationID   string `json:"correlationId,omitempty"`
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	msg := e.Code
	if e.SuggestedAction != "" {
		msg += ": " + e.SuggestedAction
	}
	if e.Message != "" {
		msg += ": " + e.Message
	}
	return msg
}

// Service reads semantic pages through the local API port.
type Service struct {
	api port
}

type port interface {
	do(ctx context.Context, q query) (queryResult, error)
}

type query struct {
	CorrelationID string
	SchemaVersion string
	SessionID     string
	Kind          string
	Cursor        string
	Limit         int
	Lens          string
	FocusID       string
	NodeID        string
	EvidenceID    string
}

type queryResult struct {
	SchemaVersion string
	GraphVersion  int64
	Snapshot      Snapshot
	Data          json.RawMessage
}

// New binds the local API port. A nil client fails closed on CallTool.
func New(c *Client) *Service {
	s := &Service{}
	if c != nil {
		s.api = c
	}
	return s
}

// CallTool returns one paged semantic result for an agent principal.
func (s *Service) CallTool(ctx context.Context, call ToolCall, principal AgentPrincipal) (ToolResult, error) {
	if err := ctx.Err(); err != nil {
		return ToolResult{}, err
	}
	if err := checkSchema(call.SchemaVersion); err != nil {
		return ToolResult{}, err
	}
	if call.Limit < 0 || call.Limit > maxPageSize {
		return ToolResult{}, &Error{Code: codePageLimit, SuggestedAction: actionPage}
	}
	switch call.Name {
	case toolGraph:
		return ToolResult{}, &Error{Code: codeUnsupported, SuggestedAction: actionWholeGraph}
	case toolRecordDecision, toolRecordHuman:
		return ToolResult{}, refuseHuman(principal)
	case toolOverview, toolNode, toolEvidence, toolCoverage:
		if s == nil || s.api == nil {
			return ToolResult{}, &Error{Code: codeUnsupported, SuggestedAction: actionUnsupported}
		}
		return s.query(ctx, call)
	default:
		return ToolResult{}, &Error{Code: codeUnsupported, SuggestedAction: actionUnsupported}
	}
}

func refuseHuman(AgentPrincipal) error {
	return &Error{Code: codeHuman, SuggestedAction: actionHuman}
}

func (s *Service) query(ctx context.Context, call ToolCall) (ToolResult, error) {
	schema := call.SchemaVersion
	if schema == "" {
		schema = SchemaVersion
	}
	kind := kindOf(call.Name)
	res, err := s.api.do(ctx, query{
		CorrelationID: call.CorrelationID,
		SchemaVersion: schema,
		SessionID:     call.SessionID,
		Kind:          kind,
		Cursor:        call.Cursor,
		Limit:         call.Limit,
		Lens:          call.Lens,
		FocusID:       call.FocusID,
		NodeID:        call.NodeID,
		EvidenceID:    call.EvidenceID,
	})
	if err != nil {
		return ToolResult{}, err
	}
	out := ToolResult{
		SchemaVersion: res.SchemaVersion,
		SessionID:     call.SessionID,
		GraphVersion:  res.GraphVersion,
		Snapshot:      res.Snapshot,
	}
	if out.SchemaVersion == "" {
		out.SchemaVersion = SchemaVersion
	}
	switch kind {
	case kindView:
		return fillOverview(out, call, res.Data)
	case kindNode:
		return fillNode(out, res.Data)
	case kindEvidence:
		return fillEvidence(out, res.Data)
	case kindCoverage:
		return fillCoverage(out, res.Data)
	default:
		return ToolResult{}, &Error{Code: codeUnsupported, SuggestedAction: actionUnsupported}
	}
}

func kindOf(name string) string {
	switch name {
	case toolOverview:
		return kindView
	case toolNode:
		return kindNode
	case toolEvidence:
		return kindEvidence
	case toolCoverage:
		return kindCoverage
	default:
		return ""
	}
}

func checkSchema(v string) error {
	if v == "" {
		return nil
	}
	major, err := schemaMajor(v)
	if err != nil || major != 1 {
		return &Error{Code: codeUnsupportedSchema, SuggestedAction: actionUpgrade}
	}
	return nil
}

func schemaMajor(v string) (int, error) {
	head, _, _ := strings.Cut(v, ".")
	if head == "" {
		return 0, fmt.Errorf("schema")
	}
	for _, r := range head {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("schema")
		}
	}
	n, err := strconv.Atoi(head)
	if err != nil {
		return 0, err
	}
	return n, nil
}

type wireOverview struct {
	Lens           string      `json:"lens"`
	AllowedActions []string    `json:"allowedActions"`
	Entries        []wireEntry `json:"entries"`
	Roots          []wireRef   `json:"roots"`
	Parent         *wireRef    `json:"parent"`
	Current        *wireRef    `json:"current"`
	Next           []wireRef   `json:"next"`
	NextCursor     string      `json:"nextCursor"`
	HasMore        bool        `json:"hasMore"`
}

type wireEntry struct {
	ID         string   `json:"id"`
	Type       string   `json:"type"`
	Title      string   `json:"title"`
	Provenance string   `json:"provenance"`
	Assessment string   `json:"assessment"`
	Node       *wireRef `json:"node"`
}

type wireRef struct {
	ID    string `json:"id"`
	Type  string `json:"type"`
	Title string `json:"title"`
}

type wireNode struct {
	ID         string          `json:"id"`
	Type       string          `json:"type"`
	Title      string          `json:"title"`
	Summary    string          `json:"summary"`
	Provenance json.RawMessage `json:"provenance"`
}

type wireEvidence struct {
	ID      string    `json:"id"`
	Outcome string    `json:"outcome"`
	Diff    string    `json:"diff"`
	Before  *wireSide `json:"before"`
	After   *wireSide `json:"after"`
}

type wireSide struct {
	Side        string `json:"side"`
	Path        string `json:"path"`
	ContentHash string `json:"contentHash"`
	Text        string `json:"text"`
}

type wireCoverage struct {
	StrictCoverageLabel string `json:"strictCoverageLabel"`
	Denominator         int    `json:"denominator"`
	Satisfied           int    `json:"satisfied"`
	Partial             int    `json:"partial"`
	Missing             int    `json:"missing"`
	Stale               int    `json:"stale"`
	Waived              int    `json:"waived"`
	ReadinessOK         bool   `json:"readinessOk"`
	VisitedDistinct     int    `json:"visitedDistinct"`
}

func fillOverview(out ToolResult, call ToolCall, data json.RawMessage) (ToolResult, error) {
	var wire wireOverview
	if err := unmarshal(data, &wire); err != nil {
		return ToolResult{}, err
	}
	view := Overview{
		Lens:    wire.Lens,
		Entries: mapEntries(wire.Entries),
		Roots:   mapRefs(wire.Roots),
		Parent:  mapRefPtr(wire.Parent),
		Current: mapRefPtr(wire.Current),
		Next:    mapRefs(wire.Next),
	}
	acts := describeActions(wire.AllowedActions)
	out.Data.Overview = &view
	out.NextActions = acts
	out.Pagination = Pagination{NextCursor: wire.NextCursor, Limit: call.Limit, HasMore: wire.HasMore}
	if wire.HasMore {
		out.Warnings = []string{"partial"}
	}
	out.Text = formatOverview(view, wire.HasMore, wire.NextCursor, out.SessionID, out.GraphVersion, acts)
	return out, nil
}

func fillNode(out ToolResult, data json.RawMessage) (ToolResult, error) {
	var wire wireNode
	if err := unmarshal(data, &wire); err != nil {
		return ToolResult{}, err
	}
	status, err := provenanceStatus(wire.Provenance)
	if err != nil {
		return ToolResult{}, err
	}
	node := Node{ID: wire.ID, Type: wire.Type, Title: wire.Title, Summary: wire.Summary, Provenance: status}
	out.Data.Node = &node
	out.Text = formatNode(node, out.SessionID, out.GraphVersion)
	return out, nil
}

func fillEvidence(out ToolResult, data json.RawMessage) (ToolResult, error) {
	var wire wireEvidence
	if err := unmarshal(data, &wire); err != nil {
		return ToolResult{}, err
	}
	ev := Evidence{ID: wire.ID, Outcome: wire.Outcome, Diff: wire.Diff, Before: mapSide(wire.Before), After: mapSide(wire.After)}
	out.Data.Evidence = &ev
	out.Text = formatEvidence(ev, out.SessionID, out.GraphVersion)
	return out, nil
}

func fillCoverage(out ToolResult, data json.RawMessage) (ToolResult, error) {
	var wire wireCoverage
	if err := unmarshal(data, &wire); err != nil {
		return ToolResult{}, err
	}
	cov := Coverage{
		StrictCoverageLabel: wire.StrictCoverageLabel,
		Denominator:         wire.Denominator,
		Satisfied:           wire.Satisfied,
		Partial:             wire.Partial,
		Missing:             wire.Missing,
		Stale:               wire.Stale,
		Waived:              wire.Waived,
		ReadinessOK:         wire.ReadinessOK,
		VisitedDistinct:     wire.VisitedDistinct,
	}
	out.Data.Coverage = &cov
	out.Text = formatCoverage(cov, out.SessionID, out.GraphVersion)
	return out, nil
}

func unmarshal(data json.RawMessage, dest any) error {
	if len(bytes.TrimSpace(data)) == 0 {
		return fmt.Errorf("empty result")
	}
	if err := json.Unmarshal(data, dest); err != nil {
		return fmt.Errorf("result: %w", err)
	}
	return nil
}

func provenanceStatus(raw json.RawMessage) (string, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return "", nil
	}
	if raw[0] == '"' {
		var status string
		if err := json.Unmarshal(raw, &status); err != nil {
			return "", fmt.Errorf("provenance: %w", err)
		}
		return status, nil
	}
	var obj struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(raw, &obj); err != nil {
		return "", fmt.Errorf("provenance: %w", err)
	}
	return obj.Status, nil
}

func mapEntries(in []wireEntry) []Entry {
	if in == nil {
		return nil
	}
	out := make([]Entry, len(in))
	for i, e := range in {
		id, typ, title := e.ID, e.Type, e.Title
		if e.Node != nil {
			if e.Node.ID != "" {
				id = e.Node.ID
			}
			if e.Node.Type != "" {
				typ = e.Node.Type
			}
			if e.Node.Title != "" {
				title = e.Node.Title
			}
		}
		out[i] = Entry{ID: id, Type: typ, Title: title, Provenance: e.Provenance, Assessment: e.Assessment}
	}
	return out
}

func mapRefs(in []wireRef) []Ref {
	if in == nil {
		return nil
	}
	out := make([]Ref, len(in))
	for i, r := range in {
		out[i] = mapRef(r)
	}
	return out
}

func mapRefPtr(in *wireRef) *Ref {
	if in == nil {
		return nil
	}
	r := mapRef(*in)
	return &r
}

func mapRef(r wireRef) Ref {
	return Ref{ID: r.ID, Type: r.Type, Title: r.Title}
}

func mapSide(in *wireSide) *Side {
	if in == nil {
		return nil
	}
	s := Side{Side: in.Side, Path: in.Path, ContentHash: in.ContentHash, Text: in.Text}
	return &s
}

func describeActions(names []string) []NextAction {
	if names == nil {
		return nil
	}
	out := make([]NextAction, len(names))
	for i, name := range names {
		out[i] = NextAction{Name: name, Description: describeAction(name)}
	}
	return out
}

func describeAction(name string) string {
	switch name {
	case toolRecordDecision:
		return "record a human decision on the human channel; an agent cannot confirm it"
	case "record_visit":
		return "record that this item was opened"
	case "record_feedback":
		return "record a verdict on this item"
	case "propose_decision":
		return "propose a decision for a human to confirm"
	default:
		return name
	}
}

type textRow struct {
	title      string
	provenance string
	assessment string
}

func formatOverview(view Overview, partial bool, cursor, session string, version int64, acts []NextAction) string {
	var b strings.Builder
	b.WriteString("roots")
	if partial {
		b.WriteString(" partial")
	}
	for _, row := range overviewRows(view) {
		b.WriteByte('\n')
		b.WriteString("  ")
		b.WriteString(row.title)
		if row.provenance != "" {
			b.WriteByte('\n')
			b.WriteString("  ")
			b.WriteString(row.provenance)
		}
		if row.assessment != "" {
			b.WriteByte('\n')
			b.WriteString("  ")
			b.WriteString(row.assessment)
		}
	}
	if view.Parent != nil {
		b.WriteString("\nparent: ")
		b.WriteString(view.Parent.Title)
	}
	if view.Current != nil {
		b.WriteString("\ncurrent: ")
		b.WriteString(view.Current.Title)
	}
	for _, next := range view.Next {
		b.WriteString("\nnext: ")
		b.WriteString(next.Title)
	}
	if cursor != "" {
		b.WriteString("\nnextCursor: ")
		b.WriteString(cursor)
	}
	fmt.Fprintf(&b, "\ngraph:%d session:%s", version, session)
	for _, act := range acts {
		fmt.Fprintf(&b, "\naction: %s: %s", act.Name, act.Description)
	}
	return b.String()
}

func overviewRows(view Overview) []textRow {
	if len(view.Entries) > 0 {
		rows := make([]textRow, len(view.Entries))
		for i, e := range view.Entries {
			rows[i] = textRow{title: e.Title, provenance: e.Provenance, assessment: e.Assessment}
		}
		return rows
	}
	rows := make([]textRow, len(view.Roots))
	for i, r := range view.Roots {
		rows[i] = textRow{title: r.Title}
	}
	return rows
}

func formatNode(n Node, session string, version int64) string {
	return fmt.Sprintf("  %s\n  %s\ntype: %s\nsummary: %s\ngraph:%d session:%s",
		n.Title, n.Provenance, n.Type, n.Summary, version, session)
}

func formatEvidence(e Evidence, session string, version int64) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\noutcome=%s", e.ID, e.Outcome)
	if e.Before != nil {
		fmt.Fprintf(&b, "\nbefore %s %s %s", e.Before.Side, e.Before.Path, e.Before.Text)
	}
	if e.After != nil {
		fmt.Fprintf(&b, "\nafter %s %s %s", e.After.Side, e.After.Path, e.After.Text)
	}
	fmt.Fprintf(&b, "\ndiff %s\ngraph:%d session:%s", e.Diff, version, session)
	return b.String()
}

func formatCoverage(c Coverage, session string, version int64) string {
	return fmt.Sprintf("denominator=%d\nsatisfied=%d\npartial=%d\nmissing=%d\nstale=%d\nwaived=%d\nstrict=%s\nreadiness=%t\nvisited=%d\ngraph:%d session:%s",
		c.Denominator, c.Satisfied, c.Partial, c.Missing, c.Stale, c.Waived, c.StrictCoverageLabel, c.ReadinessOK, c.VisitedDistinct, version, session)
}
