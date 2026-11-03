package mcp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jedrz/changegraph/internal/adapters/mcp"
	"github.com/jedrz/changegraph/internal/agent"
	"github.com/jedrz/changegraph/internal/transport/localapi"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	agentToken    = "q46-agent-token"
	humanToken    = "q46-human-token"
	secretFixture = "sk-abcdefghij1234"
	logMarker     = "mcp-stderr"
)

// q46Fixture is one behavior page, one evidence record, an empty page, and a graph the tools must not return.
// secretFixture is the T21 outgoing-scan sample planted in the evidence text.
const q46Fixture = `{
  "snapshot": {"repoId": "repo", "baseSha": "base", "headSha": "head"},
  "overview": {
    "lens": "behavior",
    "allowedActions": ["record_decision", "record_visit", "record_feedback"],
    "entries": [
      {"id": "beh-1", "type": "behavior", "title": "Retry policy", "provenance": "INTERPRETATION", "assessment": "affected"}
    ],
    "roots": [{"id": "beh-1", "type": "behavior", "title": "Retry policy"}],
    "parent": {"id": "chg-1", "type": "change", "title": "Payment change"},
    "current": {"id": "beh-1", "type": "behavior", "title": "Retry policy"},
    "next": [{"id": "ev-1", "type": "evidence", "title": "Test log"}],
    "nextCursor": "v3|behavior|1",
    "hasMore": true
  },
  "empty": {
    "lens": "missing",
    "allowedActions": [],
    "entries": [],
    "roots": [],
    "hasMore": false
  },
  "evidence": {
    "id": "ev-1",
    "outcome": "NOT_RUN",
    "diff": "changed retry",
    "before": {"side": "BASE", "path": "Pay.java", "contentHash": "hash-base", "text": "BEFORE"},
    "after": {"side": "HEAD", "path": "Pay.java", "contentHash": "hash-head", "text": "sk-abcdefghij1234"}
  },
  "graph": {
    "nodes": [{"id": "secret-node"}],
    "edges": [{"id": "e-secret", "fromId": "beh-1", "toId": "ev-1"}]
  }
}`

func TestMain(m *testing.M) {
	if os.Getenv("CHANGEGRAPH_MCP_HOST") == "1" {
		os.Exit(runHost())
	}
	os.Exit(m.Run())
}

func TestMCPPermissions(t *testing.T) {
	doc := loadFixture(t)
	h := newHarness(t, doc)
	link := h.dial(t)

	t.Run("positive", func(t *testing.T) {
		names := toolNames(t, link.session)
		for _, name := range []string{"get_overview", "get_node", "get_evidence", "get_coverage", "record_decision", "record_human_review"} {
			if !names[name] {
				t.Fatalf("missing tool %s in %v", name, names)
			}
		}
		overview := callOK(t, link.session, "get_overview", map[string]any{
			"sessionId": "sess-1", "schemaVersion": agent.SchemaVersion, "lens": "behavior", "focusId": "beh-1", "limit": 1,
		})
		text := textOf(t, overview)
		if !strings.Contains(text, "Retry policy") || !strings.Contains(text, "action: record_decision:") {
			t.Fatalf("overview text is incomplete: %s", text)
		}
		assertNoGraph(t, text)
		if auth := h.auth(); auth != "Bearer "+agentToken || strings.Contains(auth, humanToken) {
			t.Fatalf("worker auth = %q", auth)
		}

		empty := callOK(t, link.session, "get_overview", map[string]any{
			"sessionId": "sess-1", "schemaVersion": agent.SchemaVersion, "lens": "missing",
		})
		emptyText := textOf(t, empty)
		if !strings.Contains(emptyText, "roots") || strings.Contains(emptyText, "Retry policy") {
			t.Fatalf("empty page = %s", emptyText)
		}

		evidence := callOK(t, link.session, "get_evidence", map[string]any{
			"sessionId": "sess-1", "schemaVersion": agent.SchemaVersion, "evidenceId": "ev-1",
		})
		ev := textOf(t, evidence)
		if strings.Contains(ev, secretFixture) || !strings.Contains(ev, "[REDACTED]") || !strings.Contains(ev, "outcome=NOT_RUN") {
			t.Fatalf("evidence text = %s", ev)
		}
		assertNoGraph(t, ev)
	})

	t.Run("stdout_protocol_stderr_logs", func(t *testing.T) {
		raw := link.protocol.String()
		logs := link.logs.String()
		assertProtocol(t, raw)
		if !strings.Contains(logs, logMarker) {
			t.Fatalf("stderr logs = %q", logs)
		}
		if strings.Contains(logs, agentToken) || strings.Contains(logs, humanToken) || strings.Contains(logs, secretFixture) {
			t.Fatal("logs contain a secret or credential")
		}
	})

	t.Run("context_deadline", func(t *testing.T) {
		want := time.Now().Add(4 * time.Second).UTC()
		_ = callOK(t, link.session, "get_overview", map[string]any{
			"sessionId": "sess-1", "schemaVersion": agent.SchemaVersion, "lens": "behavior", "limit": 1,
			"deadline": want.Format(time.RFC3339Nano),
		})
		got, ok := h.deadline()
		if !ok {
			t.Fatal("deadline did not reach the worker API")
		}
		if delta := got.Sub(want); delta < -time.Second || delta > time.Second {
			t.Fatalf("worker deadline = %s, want %s", got.Format(time.RFC3339Nano), want.Format(time.RFC3339Nano))
		}
	})

	t.Run("pagination", func(t *testing.T) {
		before, commands := h.counts()
		refused := callOK(t, link.session, "get_overview", map[string]any{
			"sessionId": "sess-1", "schemaVersion": agent.SchemaVersion, "lens": "behavior", "limit": 101,
		})
		requireRefusal(t, refused, "PAGE_LIMIT")
		after, commandsAfter := h.counts()
		if after != before || commandsAfter != commands || commandsAfter != 0 {
			t.Fatalf("page limit reached the worker queries=%d commands=%d", after, commandsAfter)
		}
		page := callOK(t, link.session, "get_overview", map[string]any{
			"sessionId": "sess-1", "schemaVersion": agent.SchemaVersion, "lens": "behavior", "limit": 1,
		})
		text := textOf(t, page)
		if !strings.Contains(text, "partial") || !strings.Contains(text, "nextCursor: v3|behavior|1") {
			t.Fatalf("page text = %s", text)
		}
	})

	t.Run("schema_mismatch", func(t *testing.T) {
		before, commands := h.counts()
		mismatch := callOK(t, link.session, "get_overview", map[string]any{
			"sessionId": "sess-1", "schemaVersion": "2.0", "lens": "behavior",
		})
		requireRefusal(t, mismatch, "UNSUPPORTED_SCHEMA")
		bad, err := link.session.CallTool(context.Background(), &sdk.CallToolParams{
			Name:      "get_overview",
			Arguments: map[string]any{"sessionId": "sess-1", "limit": "many"},
		})
		if err != nil && (bad == nil || !bad.IsError) {
			if queries, _ := h.counts(); queries != before {
				t.Fatalf("schema rejection called the worker: %v", err)
			}
		} else {
			body := ""
			if bad != nil {
				body = textOf(t, bad)
			}
			if bad == nil || !bad.IsError || !strings.Contains(strings.ToLower(body), "argument") {
				t.Fatalf("input schema mismatch = err %v body %s", err, body)
			}
		}
		after, commandsAfter := h.counts()
		if after != before || commandsAfter != commands {
			t.Fatalf("schema mismatch reached the worker queries=%d commands=%d", after, commandsAfter)
		}
	})

	t.Run("human", func(t *testing.T) {
		_, commands := h.counts()
		res := callOK(t, link.session, "record_human_review", map[string]any{
			"sessionId": "sess-1", "schemaVersion": agent.SchemaVersion, "nodeId": "beh-1", "authorKind": "HUMAN",
		})
		requireRefusal(t, res, "HUMAN_ACTOR_REQUIRED")
		if _, commandsAfter := h.counts(); commandsAfter != commands || commandsAfter != 0 {
			t.Fatalf("human record issued %d commands", commandsAfter)
		}
	})

	t.Run("passed", func(t *testing.T) {
		_, commands := h.counts()
		res := callOK(t, link.session, "record_decision", map[string]any{
			"sessionId": "sess-1", "schemaVersion": agent.SchemaVersion, "nodeId": "beh-1",
			"authorKind": "HUMAN", "status": "PASSED", "outcome": "PASSED",
		})
		requireRefusal(t, res, "HUMAN_ACTOR_REQUIRED")
		if _, commandsAfter := h.counts(); commandsAfter != commands || commandsAfter != 0 {
			t.Fatalf("PASSED record issued %d commands", commandsAfter)
		}
	})

	t.Run("cancellation", func(t *testing.T) {
		blocked := h.dial(t)
		callCtx, cancel := context.WithCancel(context.Background())
		errc := make(chan error, 1)
		go func() {
			_, err := blocked.session.CallTool(callCtx, &sdk.CallToolParams{
				Name: "get_node",
				Arguments: map[string]any{
					"sessionId": "sess-1", "schemaVersion": agent.SchemaVersion, "nodeId": "block",
				},
			})
			errc <- err
		}()
		select {
		case <-h.started:
		case <-time.After(3 * time.Second):
			cancel()
			t.Fatal("cancelled call did not reach the worker API")
		}
		cancel()
		select {
		case err := <-errc:
			if err == nil {
				t.Fatal("cancelled call returned a result")
			}
		case <-time.After(3 * time.Second):
			t.Fatal("cancellation did not finish the call")
		}
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if h.cancelled() {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatal("cancellation did not reach the worker API")
	})

	t.Run("real_host", func(t *testing.T) {
		cmd := exec.Command(os.Args[0])
		cmd.Env = envWith(
			"CHANGEGRAPH_MCP_HOST=1",
			"CHANGEGRAPH_MCP_PORT="+strconv.Itoa(h.port),
			"CHANGEGRAPH_MCP_TOKEN="+agentToken,
		)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		client := sdk.NewClient(&sdk.Implementation{Name: "q46-real-host", Version: "v0"}, nil)
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		session, err := client.Connect(ctx, &sdk.CommandTransport{Command: cmd, TerminateDuration: 500 * time.Millisecond}, nil)
		if err != nil {
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
			t.Fatalf("real host connect: %v\nstderr:\n%s", err, stderr.String())
		}
		defer session.Close()
		res := callOK(t, session, "get_overview", map[string]any{
			"sessionId": "sess-1", "schemaVersion": agent.SchemaVersion, "lens": "behavior", "limit": 1,
		})
		text := textOf(t, res)
		if !strings.Contains(text, "Retry policy") || !strings.Contains(text, "nextCursor: v3|behavior|1") {
			t.Fatalf("real host text = %s", text)
		}
		assertNoGraph(t, text)
		_ = session.Close()
		logs := stderr.String()
		if !strings.Contains(logs, logMarker) {
			t.Fatalf("real host stderr = %q", logs)
		}
		if strings.Contains(logs, agentToken) || strings.Contains(logs, humanToken) {
			t.Fatal("real host stderr contains a credential")
		}
		if auth := h.auth(); auth != "Bearer "+agentToken {
			t.Fatalf("real host worker auth = %q", auth)
		}
	})
}

func runHost() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	port, err := strconv.Atoi(os.Getenv("CHANGEGRAPH_MCP_PORT"))
	if err != nil || port <= 0 {
		io.WriteString(os.Stderr, "mcp host: port\n")
		return 1
	}
	token := os.Getenv("CHANGEGRAPH_MCP_TOKEN")
	if token == "" {
		io.WriteString(os.Stderr, "mcp host: credential\n")
		return 1
	}
	raw := localapi.NewClient(localapi.Endpoint{
		Port:       port,
		Protocol:   localapi.ProtocolMajor,
		InstanceID: "q46-host",
		Token:      token,
	}, &http.Client{Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}})
	server := mcp.NewServer(agent.New(agent.NewClient(raw)), agent.AgentPrincipal{ID: localapi.AgentActorID}, os.Stderr)
	if err := mcp.RunStdio(ctx, server); err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, io.EOF) {
		io.WriteString(os.Stderr, "mcp host: failed\n")
		return 1
	}
	return 0
}

type fixtureDoc struct {
	Snapshot json.RawMessage `json:"snapshot"`
	Overview json.RawMessage `json:"overview"`
	Empty    json.RawMessage `json:"empty"`
	Evidence json.RawMessage `json:"evidence"`
	Graph    json.RawMessage `json:"graph"`
}

func loadFixture(t *testing.T) fixtureDoc {
	t.Helper()
	if !json.Valid([]byte(q46Fixture)) {
		t.Fatal("fixture: invalid json")
	}
	var doc fixtureDoc
	if err := json.Unmarshal([]byte(q46Fixture), &doc); err != nil {
		t.Fatalf("fixture: %v", err)
	}
	if !bytes.Contains(doc.Graph, []byte("e-secret")) || !bytes.Contains(doc.Graph, []byte("secret-node")) {
		t.Fatal("fixture: graph marker missing")
	}
	if !bytes.Contains(doc.Evidence, []byte(secretFixture)) {
		t.Fatal("fixture: redaction marker missing")
	}
	return doc
}

type harness struct {
	doc     fixtureDoc
	svc     *agent.Service
	port    int
	mu      sync.Mutex
	queries int
	cmds    int
	authz   string
	due     time.Time
	hasDue  bool
	done    bool
	started chan struct{}
}

func newHarness(t *testing.T, doc fixtureDoc) *harness {
	t.Helper()
	h := &harness{doc: doc, started: make(chan struct{}, 1)}
	srv := httptest.NewServer(http.HandlerFunc(h.serve))
	t.Cleanup(srv.Close)
	_, portText, err := net.SplitHostPort(srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	h.port = port
	hc := srv.Client()
	hc.Timeout = 0
	hc.Transport = roundTrip{base: hc.Transport, h: h}
	h.svc = agent.New(agent.NewClient(localapi.NewClient(localapi.Endpoint{
		Port:       port,
		Protocol:   localapi.ProtocolMajor,
		InstanceID: "q46",
		Token:      agentToken,
	}, hc)))
	return h
}

func (h *harness) counts() (queries, commands int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.queries, h.cmds
}

func (h *harness) auth() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.authz
}

func (h *harness) deadline() (time.Time, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.due, h.hasDue
}

func (h *harness) cancelled() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.done
}

func (h *harness) serve(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/v1/commands" {
		h.mu.Lock()
		h.cmds++
		h.mu.Unlock()
		writeErr(w, http.StatusForbidden, localapi.CodeHumanActorRequired, "use the human credential to record this decision")
		return
	}
	if r.URL.Path != "/v1/queries" || r.Method != http.MethodPost {
		http.NotFound(w, r)
		return
	}
	h.mu.Lock()
	h.queries++
	h.authz = r.Header.Get("Authorization")
	h.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer "+agentToken {
		writeErr(w, http.StatusUnauthorized, localapi.CodeUnauthorized, "use the agent credential")
		return
	}
	var req localapi.Request
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, localapi.CodeInvalidInput, "correct the request and retry")
		return
	}
	if req.SessionID != "sess-1" {
		writeErr(w, http.StatusBadRequest, localapi.CodeInvalidInput, "correct the request and retry")
		return
	}
	payload, _ := req.Payload.(map[string]any)
	if req.Kind == string(localapi.QueryGetNode) && payload["nodeId"] == "block" {
		select {
		case h.started <- struct{}{}:
		default:
		}
		<-r.Context().Done()
		h.mu.Lock()
		h.done = true
		h.mu.Unlock()
		return
	}
	var data json.RawMessage
	switch localapi.QueryKind(req.Kind) {
	case localapi.QueryGetView:
		if payload["lens"] == "missing" {
			data = h.doc.Empty
		} else {
			data = h.doc.Overview
		}
	case localapi.QueryGetEvidence:
		data = h.doc.Evidence
	case localapi.QueryGetNode:
		data = json.RawMessage(`{"id":"beh-1","type":"behavior","title":"Retry policy","summary":"retry changed","provenance":{"status":"INTERPRETATION"}}`)
	case localapi.QueryGetCoverage:
		data = json.RawMessage(`{"strictCoverageLabel":"0%","denominator":0,"satisfied":0,"partial":0,"missing":0,"stale":0,"waived":0,"readinessOk":false,"visitedDistinct":0}`)
	default:
		writeErr(w, http.StatusBadRequest, localapi.CodeUnsupported, "use a supported command or query")
		return
	}
	writeOK(w, req.CorrelationID, h.doc.Snapshot, data)
}

type roundTrip struct {
	base http.RoundTripper
	h    *harness
}

func (rt roundTrip) RoundTrip(r *http.Request) (*http.Response, error) {
	if dl, ok := r.Context().Deadline(); ok {
		rt.h.mu.Lock()
		rt.h.due = dl
		rt.h.hasDue = true
		rt.h.mu.Unlock()
	}
	base := rt.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(r)
}

type link struct {
	session  *sdk.ClientSession
	logs     *lockedBuf
	protocol *lockedBuf
}

func (h *harness) dial(t *testing.T) *link {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	logs := &lockedBuf{}
	protocol := &lockedBuf{}
	server := mcp.NewServer(h.svc, agent.AgentPrincipal{ID: localapi.AgentActorID}, logs)
	clientRead, serverWrite := io.Pipe()
	serverRead, clientWrite := io.Pipe()
	errc := make(chan error, 1)
	go func() {
		errc <- server.Run(ctx, &sdk.IOTransport{
			Reader: serverRead,
			Writer: teeCloser{w: serverWrite, copy: protocol},
		})
	}()
	client := sdk.NewClient(&sdk.Implementation{Name: "q46", Version: "v0"}, nil)
	session, err := client.Connect(ctx, &sdk.IOTransport{Reader: clientRead, Writer: clientWrite}, nil)
	if err != nil {
		cancel()
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() {
		_ = session.Close()
		cancel()
		select {
		case <-errc:
		case <-time.After(5 * time.Second):
		}
	})
	return &link{session: session, logs: logs, protocol: protocol}
}

type teeCloser struct {
	w    io.WriteCloser
	copy *lockedBuf
}

func (t teeCloser) Write(p []byte) (int, error) {
	_, _ = t.copy.Write(p)
	return t.w.Write(p)
}

func (t teeCloser) Close() error { return t.w.Close() }

type lockedBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func callOK(t *testing.T, session *sdk.ClientSession, name string, args map[string]any) *sdk.CallToolResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	res, err := session.CallTool(ctx, &sdk.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return res
}

func requireRefusal(t *testing.T, res *sdk.CallToolResult, code string) {
	t.Helper()
	if res == nil || !res.IsError {
		t.Fatalf("expected refusal %s, got %#v", code, res)
	}
	if !strings.Contains(textOf(t, res), code) {
		t.Fatalf("refusal %q does not contain %s", textOf(t, res), code)
	}
}

func textOf(t *testing.T, res *sdk.CallToolResult) string {
	t.Helper()
	if res == nil || len(res.Content) == 0 {
		t.Fatal("empty tool result")
	}
	text, ok := res.Content[0].(*sdk.TextContent)
	if !ok {
		t.Fatalf("content type %T", res.Content[0])
	}
	return text.Text
}

func toolNames(t *testing.T, session *sdk.ClientSession) map[string]bool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	listed, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	names := make(map[string]bool, len(listed.Tools))
	for _, tool := range listed.Tools {
		names[tool.Name] = true
	}
	return names
}

func assertProtocol(t *testing.T, raw string) {
	t.Helper()
	if strings.TrimSpace(raw) == "" {
		t.Fatal("stdout had no protocol")
	}
	if strings.Contains(raw, logMarker) {
		t.Fatal("stdout contained a log line")
	}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var msg struct {
			JSONRPC string `json:"jsonrpc"`
		}
		if err := json.Unmarshal([]byte(line), &msg); err != nil || msg.JSONRPC != "2.0" {
			t.Fatalf("stdout is not only protocol: %s", line)
		}
	}
}

func assertNoGraph(t *testing.T, text string) {
	t.Helper()
	if strings.Contains(text, "e-secret") || strings.Contains(text, "secret-node") {
		t.Fatalf("result includes the graph: %s", text)
	}
}

func writeOK(w http.ResponseWriter, corr string, snap, data json.RawMessage) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(struct {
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
	})
}

func writeErr(w http.ResponseWriter, status int, code, action string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(struct {
		Protocol      int    `json:"protocol"`
		SchemaVersion string `json:"schemaVersion"`
		Error         struct {
			Code            string `json:"code"`
			Retryable       bool   `json:"retryable"`
			SuggestedAction string `json:"suggestedAction"`
		} `json:"error"`
	}{
		Protocol:      localapi.ProtocolMajor,
		SchemaVersion: localapi.SchemaVersion,
		Error: struct {
			Code            string `json:"code"`
			Retryable       bool   `json:"retryable"`
			SuggestedAction string `json:"suggestedAction"`
		}{Code: code, SuggestedAction: action},
	})
}

func envWith(pairs ...string) []string {
	drop := map[string]bool{}
	for _, pair := range pairs {
		key, _, _ := strings.Cut(pair, "=")
		drop[key] = true
	}
	var out []string
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if drop[key] {
			continue
		}
		out = append(out, entry)
	}
	return append(out, pairs...)
}
