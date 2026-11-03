package agent_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/jedrz/changegraph/internal/agent"
	"github.com/jedrz/changegraph/internal/transport/localapi"
)

const q45Token = "q45-agent-token"

// q45Fixture is the T36 behavior page plus one node, one evidence record, and coverage.
// The graph object is the whole-graph marker and is not a tool result.
const q45Fixture = `{
  "sessionId": "sess-1",
  "graphVersion": 3,
  "snapshot": {"repoId": "repo", "baseSha": "base", "headSha": "head"},
  "overview": {
    "sessionId": "sess-1",
    "graphVersion": 3,
    "lens": "behavior",
    "allowedActions": ["record_decision", "record_visit", "record_feedback"],
    "entries": [
      {"id": "beh-1", "type": "behavior", "title": "Retry policy", "provenance": "INTERPRETATION", "assessment": "affected"}
    ],
    "roots": [
      {"id": "beh-1", "type": "behavior", "title": "Retry policy"},
      {"id": "beh-2", "type": "behavior", "title": "Timeout"}
    ],
    "parent": {"id": "chg-1", "type": "change", "title": "Payment change"},
    "current": {"id": "beh-1", "type": "behavior", "title": "Retry policy"},
    "next": [{"id": "ev-1", "type": "evidence", "title": "Test log"}],
    "nextCursor": "v3|behavior|1",
    "hasMore": true
  },
  "node": {
    "id": "beh-1",
    "type": "behavior",
    "title": "Retry policy",
    "summary": "retry changed",
    "provenance": {"status": "INTERPRETATION", "schemaVersion": "1.0"}
  },
  "evidence": {
    "id": "ev-1",
    "outcome": "NOT_RUN",
    "diff": "changed retry",
    "before": {"side": "BASE", "path": "Pay.java", "contentHash": "hash-base", "text": "BEFORE-TEXT"},
    "after": {"side": "HEAD", "path": "Pay.java", "contentHash": "hash-head", "text": "AFTER-TEXT"}
  },
  "coverage": {
    "strictCoverageLabel": "58.3%",
    "denominator": 12,
    "satisfied": 7,
    "partial": 2,
    "missing": 1,
    "stale": 1,
    "waived": 1,
    "readinessOk": false,
    "visitedDistinct": 1
  },
  "graph": {
    "nodes": [{"id": "secret-node"}],
    "edges": [{"id": "e-secret", "fromId": "beh-1", "toId": "ev-1"}]
  }
}`

const overviewText = `roots partial
  Retry policy
  INTERPRETATION
  affected
parent: Payment change
current: Retry policy
next: Test log
nextCursor: v3|behavior|1
graph:3 session:sess-1
action: record_decision: record a human decision on the human channel; an agent cannot confirm it
action: record_visit: record that this item was opened
action: record_feedback: record a verdict on this item`

const nodeText = `  Retry policy
  INTERPRETATION
type: behavior
summary: retry changed
graph:3 session:sess-1`

const evidenceText = `ev-1
outcome=NOT_RUN
before BASE Pay.java BEFORE-TEXT
after HEAD Pay.java AFTER-TEXT
diff changed retry
graph:3 session:sess-1`

const coverageText = `denominator=12
satisfied=7
partial=2
missing=1
stale=1
waived=1
strict=58.3%
readiness=false
visited=1
graph:3 session:sess-1`

func TestSemanticAPI(t *testing.T) {
	doc := decodeFixture(t)

	t.Run("positive", func(t *testing.T) {
		svc := newFixtureService(t, doc, true)
		principal := agent.AgentPrincipal{ID: "local-agent"}
		ctx := context.Background()

		overview, err := svc.CallTool(ctx, agent.ToolCall{
			Name:          "get_overview",
			SessionID:     "sess-1",
			CorrelationID: "corr-overview",
			SchemaVersion: agent.SchemaVersion,
			Lens:          "behavior",
			FocusID:       "beh-1",
			Limit:         1,
		}, principal)
		if err != nil {
			t.Fatalf("overview: %v", err)
		}
		assertEnvelope(t, overview)
		if overview.Text != overviewText {
			t.Fatalf("overview text:\n%s", overview.Text)
		}
		if !reflect.DeepEqual(overview.Warnings, []string{"partial"}) {
			t.Fatalf("warnings = %#v", overview.Warnings)
		}
		if !reflect.DeepEqual(overview.Pagination, agent.Pagination{
			NextCursor: "v3|behavior|1", Limit: 1, HasMore: true,
		}) {
			t.Fatalf("pagination = %+v", overview.Pagination)
		}
		if !reflect.DeepEqual(overview.NextActions, []agent.NextAction{
			{Name: "record_decision", Description: "record a human decision on the human channel; an agent cannot confirm it"},
			{Name: "record_visit", Description: "record that this item was opened"},
			{Name: "record_feedback", Description: "record a verdict on this item"},
		}) {
			t.Fatalf("actions = %+v", overview.NextActions)
		}
		wantOverview := &agent.Overview{
			Lens: "behavior",
			Entries: []agent.Entry{{
				ID: "beh-1", Type: "behavior", Title: "Retry policy",
				Provenance: "INTERPRETATION", Assessment: "affected",
			}},
			Roots: []agent.Ref{
				{ID: "beh-1", Type: "behavior", Title: "Retry policy"},
				{ID: "beh-2", Type: "behavior", Title: "Timeout"},
			},
			Parent:  &agent.Ref{ID: "chg-1", Type: "change", Title: "Payment change"},
			Current: &agent.Ref{ID: "beh-1", Type: "behavior", Title: "Retry policy"},
			Next:    []agent.Ref{{ID: "ev-1", Type: "evidence", Title: "Test log"}},
		}
		if !reflect.DeepEqual(overview.Data.Overview, wantOverview) {
			t.Fatalf("overview = %+v", overview.Data.Overview)
		}
		if overview.Data.Node != nil || overview.Data.Evidence != nil || overview.Data.Coverage != nil {
			t.Fatal("overview result mixed other payloads")
		}
		assertNoGraph(t, overview)
		if strings.Contains(overview.Text, "BEFORE-TEXT") || strings.Contains(mustJSON(t, overview), "BEFORE-TEXT") {
			t.Fatal("overview includes evidence body")
		}

		node, err := svc.CallTool(ctx, agent.ToolCall{
			Name: "get_node", SessionID: "sess-1", SchemaVersion: agent.SchemaVersion, NodeID: "beh-1",
		}, principal)
		if err != nil {
			t.Fatalf("node: %v", err)
		}
		assertEnvelope(t, node)
		if node.Text != nodeText {
			t.Fatalf("node text:\n%s", node.Text)
		}
		wantNode := &agent.Node{
			ID: "beh-1", Type: "behavior", Title: "Retry policy",
			Summary: "retry changed", Provenance: "INTERPRETATION",
		}
		if !reflect.DeepEqual(node.Data.Node, wantNode) {
			t.Fatalf("node = %+v", node.Data.Node)
		}
		if node.Data.Overview != nil || node.Data.Evidence != nil || node.Data.Coverage != nil {
			t.Fatal("node result mixed other payloads")
		}
		assertNoGraph(t, node)
		rawNode := mustJSON(t, node)
		if strings.Contains(rawNode, "beh-2") || strings.Contains(rawNode, "Timeout") || strings.Contains(rawNode, "BEFORE-TEXT") {
			t.Fatalf("node includes other graph data: %s", rawNode)
		}

		evidence, err := svc.CallTool(ctx, agent.ToolCall{
			Name: "get_evidence", SessionID: "sess-1", SchemaVersion: agent.SchemaVersion, EvidenceID: "ev-1",
		}, principal)
		if err != nil {
			t.Fatalf("evidence: %v", err)
		}
		assertEnvelope(t, evidence)
		if evidence.Text != evidenceText {
			t.Fatalf("evidence text:\n%s", evidence.Text)
		}
		wantEvidence := &agent.Evidence{
			ID: "ev-1", Outcome: "NOT_RUN", Diff: "changed retry",
			Before: &agent.Side{Side: "BASE", Path: "Pay.java", ContentHash: "hash-base", Text: "BEFORE-TEXT"},
			After:  &agent.Side{Side: "HEAD", Path: "Pay.java", ContentHash: "hash-head", Text: "AFTER-TEXT"},
		}
		if !reflect.DeepEqual(evidence.Data.Evidence, wantEvidence) {
			t.Fatalf("evidence = %+v", evidence.Data.Evidence)
		}
		if evidence.Data.Evidence.Outcome != "NOT_RUN" {
			t.Fatalf("outcome = %s", evidence.Data.Evidence.Outcome)
		}
		assertNoGraph(t, evidence)

		coverage, err := svc.CallTool(ctx, agent.ToolCall{
			Name: "get_coverage", SessionID: "sess-1", SchemaVersion: agent.SchemaVersion,
		}, principal)
		if err != nil {
			t.Fatalf("coverage: %v", err)
		}
		assertEnvelope(t, coverage)
		if coverage.Text != coverageText {
			t.Fatalf("coverage text:\n%s", coverage.Text)
		}
		wantCoverage := &agent.Coverage{
			StrictCoverageLabel: "58.3%",
			Denominator:         12,
			Satisfied:           7,
			Partial:             2,
			Missing:             1,
			Stale:               1,
			Waived:              1,
			ReadinessOK:         false,
			VisitedDistinct:     1,
		}
		if !reflect.DeepEqual(coverage.Data.Coverage, wantCoverage) {
			t.Fatalf("coverage = %+v", coverage.Data.Coverage)
		}
		if coverage.Data.Overview != nil || coverage.Data.Node != nil || coverage.Data.Evidence != nil {
			t.Fatal("coverage result mixed other payloads")
		}
		assertNoGraph(t, coverage)
	})

	t.Run("stale_cursor", func(t *testing.T) {
		svc := newFixtureService(t, doc, true)
		_, err := svc.CallTool(context.Background(), agent.ToolCall{
			Name:          "get_overview",
			SessionID:     "sess-1",
			CorrelationID: "corr-stale",
			SchemaVersion: agent.SchemaVersion,
			Lens:          "behavior",
			Cursor:        "v99|behavior|0",
			Limit:         1,
		}, agent.AgentPrincipal{ID: "local-agent"})
		var apiErr *agent.Error
		if !errors.As(err, &apiErr) {
			t.Fatalf("error = %v", err)
		}
		if apiErr.Code != localapi.CodeStaleCursor {
			t.Fatalf("code = %s", apiErr.Code)
		}
		if apiErr.SuggestedAction != "reload the view and use the cursor for its graph version" {
			t.Fatalf("action = %s", apiErr.SuggestedAction)
		}
		if apiErr.Retryable {
			t.Fatal("stale cursor is retryable")
		}
		if apiErr.CorrelationID != "corr-stale" {
			t.Fatalf("correlation = %s", apiErr.CorrelationID)
		}
		if !strings.Contains(err.Error(), localapi.CodeStaleCursor) {
			t.Fatalf("error text = %s", err.Error())
		}
	})

	t.Run("page_limit", func(t *testing.T) {
		svc := newRejectService(t)
		_, err := svc.CallTool(context.Background(), agent.ToolCall{
			Name: "get_overview", SessionID: "sess-1", SchemaVersion: agent.SchemaVersion,
			Lens: "behavior", Limit: 101,
		}, agent.AgentPrincipal{ID: "local-agent"})
		requireCode(t, err, "PAGE_LIMIT", "request at most 100 items")
	})

	t.Run("whole_graph", func(t *testing.T) {
		svc := newRejectService(t)
		_, err := svc.CallTool(context.Background(), agent.ToolCall{
			Name: "get_graph", SessionID: "sess-1", SchemaVersion: agent.SchemaVersion,
		}, agent.AgentPrincipal{ID: "local-agent"})
		requireCode(t, err, "UNSUPPORTED", "")
		if !strings.Contains(err.Error(), "whole graph") {
			t.Fatalf("error text = %s", err.Error())
		}
	})

	t.Run("human_decision", func(t *testing.T) {
		svc := newRejectService(t)
		for _, name := range []string{"record_decision", "record_human_review"} {
			_, err := svc.CallTool(context.Background(), agent.ToolCall{
				Name: name, SessionID: "sess-1", SchemaVersion: agent.SchemaVersion, NodeID: "beh-1",
			}, agent.AgentPrincipal{ID: "local-agent"})
			requireCode(t, err, "HUMAN_ACTOR_REQUIRED", "use the human credential to record this decision")
		}
	})

	t.Run("unsupported_schema", func(t *testing.T) {
		svc := newRejectService(t)
		_, err := svc.CallTool(context.Background(), agent.ToolCall{
			Name: "get_coverage", SessionID: "sess-1", SchemaVersion: "2.0",
		}, agent.AgentPrincipal{ID: "local-agent"})
		requireCode(t, err, "UNSUPPORTED_SCHEMA", "upgrade the client to the worker protocol")
	})
}

func decodeFixture(t *testing.T) fixtureDoc {
	t.Helper()
	var doc fixtureDoc
	if err := json.Unmarshal([]byte(q45Fixture), &doc); err != nil {
		t.Fatalf("fixture: %v", err)
	}
	if !bytes.Contains(doc.Graph, []byte("e-secret")) || !bytes.Contains(doc.Graph, []byte("secret-node")) {
		t.Fatal("fixture: graph marker missing")
	}
	if bytes.Contains(doc.Overview, []byte("e-secret")) || bytes.Contains(doc.Node, []byte("e-secret")) {
		t.Fatal("fixture: graph marker leaked into a tool payload")
	}
	return doc
}

type fixtureDoc struct {
	Snapshot json.RawMessage `json:"snapshot"`
	Overview json.RawMessage `json:"overview"`
	Node     json.RawMessage `json:"node"`
	Evidence json.RawMessage `json:"evidence"`
	Coverage json.RawMessage `json:"coverage"`
	Graph    json.RawMessage `json:"graph"`
}

func newFixtureService(t *testing.T, doc fixtureDoc, checkQuery bool) *agent.Service {
	t.Helper()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/queries" || r.Method != http.MethodPost {
			t.Errorf("request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+q45Token {
			writeErr(w, http.StatusUnauthorized, "", localapi.CodeUnauthorized, "use the agent credential")
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			t.Errorf("read: %v", err)
			return
		}
		var req localapi.Request
		if err := json.Unmarshal(body, &req); err != nil {
			t.Errorf("request json: %v", err)
			return
		}
		if req.SessionID != "sess-1" {
			writeErr(w, http.StatusBadRequest, req.CorrelationID, localapi.CodeInvalidInput, "correct the request and retry")
			return
		}
		switch localapi.QueryKind(req.Kind) {
		case localapi.QueryGetView:
			if req.Cursor == "v99|behavior|0" {
				writeErr(w, http.StatusBadRequest, req.CorrelationID, localapi.CodeStaleCursor, "reload the view and use the cursor for its graph version")
				return
			}
			if checkQuery {
				payload, _ := req.Payload.(map[string]any)
				if payload["lens"] != "behavior" || payload["focusId"] != "beh-1" || req.Limit != 1 {
					t.Errorf("overview query lens=%v focus=%v limit=%d", payload["lens"], payload["focusId"], req.Limit)
				}
			}
			writeOK(w, req.CorrelationID, doc.Snapshot, doc.Overview)
		case localapi.QueryGetNode:
			payload, _ := req.Payload.(map[string]any)
			if payload["nodeId"] != "beh-1" {
				t.Errorf("node id = %#v", payload["nodeId"])
			}
			writeOK(w, req.CorrelationID, doc.Snapshot, doc.Node)
		case localapi.QueryGetEvidence:
			payload, _ := req.Payload.(map[string]any)
			if payload["evidenceId"] != "ev-1" {
				t.Errorf("evidence id = %#v", payload["evidenceId"])
			}
			writeOK(w, req.CorrelationID, doc.Snapshot, doc.Evidence)
		case localapi.QueryGetCoverage:
			writeOK(w, req.CorrelationID, doc.Snapshot, doc.Coverage)
		default:
			t.Errorf("kind %s", req.Kind)
			writeErr(w, http.StatusBadRequest, req.CorrelationID, localapi.CodeUnsupported, "use a supported command or query")
		}
	})
	return newService(t, handler)
}

func newRejectService(t *testing.T) *agent.Service {
	t.Helper()
	return newService(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("local API called for %s %s", r.Method, r.URL.Path)
		http.Error(w, "unexpected", http.StatusBadGateway)
	}))
}

func newService(t *testing.T, handler http.Handler) *agent.Service {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	_, portText, err := net.SplitHostPort(srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	client := localapi.NewClient(localapi.Endpoint{
		Port:       port,
		Protocol:   localapi.ProtocolMajor,
		InstanceID: "q45",
		Token:      q45Token,
	}, srv.Client())
	return agent.New(agent.NewClient(client))
}

func writeOK(w http.ResponseWriter, corr string, snap, data json.RawMessage) {
	w.Header().Set("Content-Type", "application/json")
	payload := struct {
		Protocol      int             `json:"protocol"`
		SchemaVersion string          `json:"schemaVersion"`
		CorrelationID string          `json:"correlationId"`
		Snapshot      json.RawMessage `json:"snapshot"`
		GraphVersion  int64           `json:"graphVersion"`
		Data          json.RawMessage `json:"data"`
	}{
		Protocol:      localapi.ProtocolMajor,
		SchemaVersion: localapi.SchemaVersion,
		CorrelationID: corr,
		Snapshot:      snap,
		GraphVersion:  3,
		Data:          data,
	}
	_ = json.NewEncoder(w).Encode(payload)
}

func writeErr(w http.ResponseWriter, status int, corr, code, action string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(struct {
		Protocol      int    `json:"protocol"`
		SchemaVersion string `json:"schemaVersion"`
		CorrelationID string `json:"correlationId"`
		Error         struct {
			Code            string `json:"code"`
			Retryable       bool   `json:"retryable"`
			SuggestedAction string `json:"suggestedAction"`
		} `json:"error"`
	}{
		Protocol:      localapi.ProtocolMajor,
		SchemaVersion: localapi.SchemaVersion,
		CorrelationID: corr,
		Error: struct {
			Code            string `json:"code"`
			Retryable       bool   `json:"retryable"`
			SuggestedAction string `json:"suggestedAction"`
		}{Code: code, SuggestedAction: action},
	})
}

func assertEnvelope(t *testing.T, got agent.ToolResult) {
	t.Helper()
	if got.SchemaVersion != agent.SchemaVersion {
		t.Fatalf("schema = %s", got.SchemaVersion)
	}
	if got.SessionID != "sess-1" || got.GraphVersion != 3 {
		t.Fatalf("session = %s version = %d", got.SessionID, got.GraphVersion)
	}
	wantSnap := agent.Snapshot{RepoID: "repo", BaseSHA: "base", HeadSHA: "head"}
	if got.Snapshot != wantSnap {
		t.Fatalf("snapshot = %+v", got.Snapshot)
	}
}

func assertNoGraph(t *testing.T, got agent.ToolResult) {
	t.Helper()
	raw := mustJSON(t, got)
	if strings.Contains(raw, "e-secret") || strings.Contains(raw, "secret-node") {
		t.Fatalf("result includes the graph: %s", raw)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func requireCode(t *testing.T, err error, code, action string) {
	t.Helper()
	var apiErr *agent.Error
	if !errors.As(err, &apiErr) {
		t.Fatalf("error = %v", err)
	}
	if apiErr.Code != code {
		t.Fatalf("code = %s", apiErr.Code)
	}
	if action != "" && apiErr.SuggestedAction != action {
		t.Fatalf("action = %s", apiErr.SuggestedAction)
	}
	if !strings.Contains(err.Error(), code) {
		t.Fatalf("error text = %s", err.Error())
	}
}
