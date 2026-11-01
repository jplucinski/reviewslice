package localapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/transport/localapi"
)

const (
	humanToken = "human-credential-secret"
	agentToken = "agent-credential-secret"
	instanceID = "instance-1"
)

func stageSnapshot() review.SnapshotRef {
	return review.SnapshotRef{
		RepoID:           "repo-1",
		BaseSHA:          "base-sha",
		HeadSHA:          "head-sha",
		DirtyContentHash: "dirty-hash",
	}
}

type fakeCall struct {
	actor engine.Actor
	req   localapi.Request
}

type fakeServices struct {
	mu     sync.Mutex
	calls  []fakeCall
	result localapi.Result
}

func (f *fakeServices) Dispatch(ctx context.Context, actor engine.Actor, req localapi.Request) (localapi.Result, error) {
	if err := ctx.Err(); err != nil {
		return localapi.Result{}, err
	}
	f.mu.Lock()
	f.calls = append(f.calls, fakeCall{actor: actor, req: req})
	result := f.result
	f.mu.Unlock()
	return result, nil
}

func (f *fakeServices) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func (f *fakeServices) last() fakeCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[len(f.calls)-1]
}

type countRead struct {
	r io.Reader
	n int
}

func (c *countRead) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += n
	return n, err
}

func testCreds() localapi.Credentials {
	return localapi.Credentials{Human: humanToken, Agent: agentToken, InstanceID: instanceID}
}

func newAPI(f *fakeServices) http.Handler {
	if f == nil {
		f = &fakeServices{}
	}
	return localapi.NewHandler(f, testCreds())
}

func do(t *testing.T, h http.Handler, method, target, token string, body []byte, ctx context.Context, mutate func(*http.Request)) *httptest.ResponseRecorder {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	}
	req := httptest.NewRequest(method, target, rdr)
	req.Host = "127.0.0.1"
	req.RemoteAddr = "127.0.0.1:4242"
	if ctx != nil {
		req = req.WithContext(ctx)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if mutate != nil {
		mutate(req)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("Access-Control-Allow-Origin = %q", got)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("Content-Type = %q", ct)
	}
	return rec
}

func decode(t *testing.T, rec *httptest.ResponseRecorder) localapi.Response {
	t.Helper()
	var resp localapi.Response
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode %s: %v", rec.Body.String(), err)
	}
	resp.StatusCode = rec.Code
	return resp
}

func envelope(t *testing.T, fields map[string]any) []byte {
	t.Helper()
	if _, ok := fields["protocol"]; !ok {
		fields["protocol"] = localapi.ProtocolMajor
	}
	if _, ok := fields["schemaVersion"]; !ok {
		fields["schemaVersion"] = localapi.SchemaVersion
	}
	if _, ok := fields["correlationId"]; !ok {
		fields["correlationId"] = "corr-1"
	}
	b, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func version(n int64) *int64 { return &n }

func commandFields(kind localapi.CommandKind, payload any) map[string]any {
	fields := map[string]any{
		"commandId":       "cmd-1",
		"expectedVersion": 1,
		"sessionId":       "sess-1",
		"kind":            kind,
		"payload":         payload,
	}
	if kind == localapi.CommandCreateSession {
		delete(fields, "expectedVersion")
		delete(fields, "sessionId")
	}
	return fields
}

func TestT65Stage1(t *testing.T) {
	snap := stageSnapshot()

	t.Run("health_and_auth", func(t *testing.T) {
		f := &fakeServices{}
		h := newAPI(f)
		rec := do(t, h, http.MethodGet, "/v1/health", "", nil, nil, nil)
		resp := decode(t, rec)
		if rec.Code != http.StatusUnauthorized || resp.Error == nil || resp.Error.Code != localapi.CodeUnauthorized || resp.Error.Retryable {
			t.Fatalf("unauthenticated health = %d %+v", rec.Code, resp.Error)
		}
		if !strings.Contains(resp.Error.SuggestedAction, "credential") {
			t.Fatalf("suggested action %q", resp.Error.SuggestedAction)
		}
		if f.count() != 0 {
			t.Fatal("health auth failure dispatched")
		}

		rec = do(t, h, http.MethodGet, "/v1/health", humanToken, nil, nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("health status %d body %s", rec.Code, rec.Body.String())
		}
		var hb struct {
			Protocol   int    `json:"protocol"`
			InstanceID string `json:"instanceId"`
			Ready      bool   `json:"ready"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &hb); err != nil {
			t.Fatal(err)
		}
		if hb.Protocol != localapi.ProtocolMajor || hb.InstanceID != instanceID || !hb.Ready {
			t.Fatalf("health = %+v", hb)
		}
		if !strings.Contains(rec.Body.String(), `"ready"`) {
			t.Fatalf("health omitted readiness: %s", rec.Body.String())
		}
		if f.count() != 0 {
			t.Fatal("health dispatched a command")
		}
	})

	t.Run("auth_before_dispatch", func(t *testing.T) {
		f := &fakeServices{}
		h := newAPI(f)
		body := envelope(t, commandFields(localapi.CommandRequestAnalysis, localapi.RequestAnalysisPayload{AnalysisID: "a1"}))
		reader := &countRead{r: bytes.NewReader(body)}
		req := httptest.NewRequest(http.MethodPost, "/v1/commands", reader)
		req.Host = "127.0.0.1"
		req.RemoteAddr = "127.0.0.1:4242"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer wrong-token-secret")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		resp := decode(t, rec)
		if rec.Code != http.StatusUnauthorized || resp.Error == nil || resp.Error.Code != localapi.CodeUnauthorized {
			t.Fatalf("bad token = %d %+v", rec.Code, resp.Error)
		}
		if reader.n != 0 || f.count() != 0 {
			t.Fatalf("read %d calls %d before auth", reader.n, f.count())
		}
		if strings.Contains(rec.Body.String(), "wrong-token-secret") {
			t.Fatalf("token leaked in body %s", rec.Body.String())
		}

		q := envelope(t, map[string]any{
			"sessionId": "sess-1",
			"kind":      localapi.QueryGetSession,
			"payload":   map[string]any{},
		})
		rec = do(t, h, http.MethodPost, "/v1/queries", "", q, nil, nil)
		resp = decode(t, rec)
		if rec.Code != http.StatusUnauthorized || resp.Error == nil || resp.Error.Code != localapi.CodeUnauthorized || f.count() != 0 {
			t.Fatalf("query without auth = %d calls %d", rec.Code, f.count())
		}
	})

	t.Run("credential_maps_actor", func(t *testing.T) {
		f := &fakeServices{}
		h := newAPI(f)
		body := envelope(t, commandFields(localapi.CommandRequestAnalysis, localapi.RequestAnalysisPayload{AnalysisID: "a1"}))
		for _, tc := range []struct {
			token string
			kind  review.AuthorKind
			id    string
		}{
			{humanToken, review.AuthorHuman, localapi.HumanActorID},
			{agentToken, review.AuthorAgent, localapi.AgentActorID},
		} {
			rec := do(t, h, http.MethodPost, "/v1/commands", tc.token, body, nil, nil)
			if rec.Code != http.StatusOK {
				t.Fatalf("%s status %d %s", tc.kind, rec.Code, rec.Body.String())
			}
		}
		if f.count() != 2 {
			t.Fatalf("calls = %d", f.count())
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.calls[0].actor.Kind != review.AuthorHuman || f.calls[0].actor.ID != localapi.HumanActorID {
			t.Fatalf("human actor %+v", f.calls[0].actor)
		}
		if f.calls[1].actor.Kind != review.AuthorAgent || f.calls[1].actor.ID != localapi.AgentActorID {
			t.Fatalf("agent actor %+v", f.calls[1].actor)
		}
		if strings.Contains(f.calls[0].actor.ID, humanToken) || strings.Contains(f.calls[1].actor.ID, agentToken) {
			t.Fatal("actor id contains a credential")
		}
	})

	t.Run("author_kind_ignored", func(t *testing.T) {
		f := &fakeServices{}
		h := newAPI(f)
		fields := commandFields(localapi.CommandRecordDecision, localapi.DecisionPayload{
			NodeID:   "node-1",
			Status:   "human_review",
			Snapshot: snap,
		})
		fields["authorKind"] = string(review.AuthorHuman)
		rec := do(t, h, http.MethodPost, "/v1/commands", agentToken, envelope(t, fields), nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d %s", rec.Code, rec.Body.String())
		}
		got := f.last()
		if got.actor.Kind != review.AuthorAgent || got.actor.ID != localapi.AgentActorID {
			t.Fatalf("actor %+v", got.actor)
		}
		if got.req.AuthorKind != "" {
			t.Fatalf("authorKind forwarded %q", got.req.AuthorKind)
		}
	})

	t.Run("protocol_and_schema", func(t *testing.T) {
		f := &fakeServices{}
		h := newAPI(f)
		fields := commandFields(localapi.CommandRequestAnalysis, localapi.RequestAnalysisPayload{AnalysisID: "a1"})
		fields["protocol"] = 99
		rec := do(t, h, http.MethodPost, "/v1/commands", humanToken, envelope(t, fields), nil, nil)
		resp := decode(t, rec)
		if rec.Code != http.StatusBadRequest || resp.Error == nil || resp.Error.Code != localapi.CodeProtocolMismatch || f.count() != 0 {
			t.Fatalf("mismatch = %d %+v calls %d", rec.Code, resp.Error, f.count())
		}
		if !strings.Contains(strings.ToLower(resp.Error.SuggestedAction), "upgrade") {
			t.Fatalf("suggested action %q", resp.Error.SuggestedAction)
		}

		fields = commandFields(localapi.CommandRequestAnalysis, localapi.RequestAnalysisPayload{AnalysisID: "a1"})
		fields["schemaVersion"] = "2.0"
		rec = do(t, h, http.MethodPost, "/v1/commands", humanToken, envelope(t, fields), nil, nil)
		resp = decode(t, rec)
		if rec.Code != http.StatusBadRequest || resp.Error == nil || resp.Error.Code != localapi.CodeUnsupportedSchema || f.count() != 0 {
			t.Fatalf("schema = %d %+v calls %d", rec.Code, resp.Error, f.count())
		}

		fields = commandFields(localapi.CommandRequestAnalysis, localapi.RequestAnalysisPayload{AnalysisID: "a1"})
		fields["schemaVersion"] = "1.1"
		rec = do(t, h, http.MethodPost, "/v1/commands", humanToken, envelope(t, fields), nil, nil)
		if rec.Code != http.StatusOK || f.count() != 1 {
			t.Fatalf("minor schema status %d calls %d body %s", rec.Code, f.count(), rec.Body.String())
		}
	})

	t.Run("body_limit", func(t *testing.T) {
		f := &fakeServices{}
		h := newAPI(f)
		payload := bytes.Repeat([]byte("x"), int(localapi.MaxBodyBytes)+1)
		rec := do(t, h, http.MethodPost, "/v1/commands", humanToken, payload, nil, nil)
		resp := decode(t, rec)
		if rec.Code != http.StatusRequestEntityTooLarge || resp.Error == nil || resp.Error.Code != localapi.CodePayloadTooLarge || f.count() != 0 {
			t.Fatalf("oversize = %d %+v calls %d", rec.Code, resp.Error, f.count())
		}
	})

	t.Run("browser_origin", func(t *testing.T) {
		f := &fakeServices{}
		h := newAPI(f)
		body := envelope(t, commandFields(localapi.CommandRequestAnalysis, localapi.RequestAnalysisPayload{AnalysisID: "a1"}))
		rec := do(t, h, http.MethodPost, "/v1/commands", humanToken, body, nil, func(r *http.Request) {
			r.Header.Set("Origin", "https://browser.example")
		})
		resp := decode(t, rec)
		if rec.Code != http.StatusForbidden || resp.Error == nil || resp.Error.Code != localapi.CodeBrowserOrigin || f.count() != 0 {
			t.Fatalf("origin = %d %+v calls %d", rec.Code, resp.Error, f.count())
		}
		if rec.Header().Get("Access-Control-Allow-Origin") != "" || rec.Header().Get("Access-Control-Allow-Credentials") != "" {
			t.Fatal("browser response advertised CORS")
		}
	})

	t.Run("page_limit", func(t *testing.T) {
		f := &fakeServices{}
		h := newAPI(f)
		view := func(limit any) []byte {
			t.Helper()
			fields := map[string]any{
				"sessionId": "sess-1",
				"kind":      localapi.QueryGetView,
				"payload":   localapi.GetViewPayload{Lens: "risk"},
			}
			if limit != nil {
				fields["limit"] = limit
			}
			return envelope(t, fields)
		}
		rec := do(t, h, http.MethodPost, "/v1/queries", humanToken, view(nil), nil, nil)
		if rec.Code != http.StatusOK || f.count() != 1 || f.last().req.Limit != localapi.DefaultPageSize {
			t.Fatalf("default limit status %d limit %d", rec.Code, f.last().req.Limit)
		}
		rec = do(t, h, http.MethodPost, "/v1/queries", humanToken, view(localapi.MaxPageSize), nil, nil)
		if rec.Code != http.StatusOK || f.last().req.Limit != localapi.MaxPageSize {
			t.Fatalf("max limit status %d req %+v", rec.Code, f.last().req)
		}
		before := f.count()
		rec = do(t, h, http.MethodPost, "/v1/queries", humanToken, view(localapi.MaxPageSize+1), nil, nil)
		resp := decode(t, rec)
		if rec.Code != http.StatusBadRequest || resp.Error == nil || resp.Error.Code != localapi.CodePageLimit || f.count() != before {
			t.Fatalf("over max = %d %+v calls %d", rec.Code, resp.Error, f.count())
		}
	})

	t.Run("wire_kinds", func(t *testing.T) {
		commands := localapi.SupportedCommands()
		queries := localapi.SupportedQueries()
		wantCommands := []localapi.CommandKind{
			localapi.CommandCreateSession,
			localapi.CommandRequestAnalysis,
			localapi.CommandCancelJob,
			localapi.CommandResumeJob,
			localapi.CommandRecordDecision,
			localapi.CommandRecordVisit,
			localapi.CommandRecordFeedback,
			localapi.CommandUpdateSnapshot,
			localapi.CommandProposeDecision,
		}
		wantQueries := []localapi.QueryKind{
			localapi.QueryGetSession,
			localapi.QueryGetJob,
			localapi.QueryGetView,
			localapi.QueryGetNode,
			localapi.QueryGetEvidence,
			localapi.QueryGetCoverage,
		}
		if strings.Join(kinds(commands), ",") != strings.Join(kinds(wantCommands), ",") {
			t.Fatalf("commands = %v", commands)
		}
		if strings.Join(kinds(queries), ",") != strings.Join(kinds(wantQueries), ",") {
			t.Fatalf("queries = %v", queries)
		}
		for _, banned := range []string{"backup", "restore", "doctor", "author_import", "events"} {
			for _, kind := range commands {
				if string(kind) == banned {
					t.Fatalf("unsupported command %s advertised", banned)
				}
			}
			for _, kind := range queries {
				if string(kind) == banned {
					t.Fatalf("unsupported query %s advertised", banned)
				}
			}
		}

		f := &fakeServices{}
		h := newAPI(f)
		cases := []struct {
			path   string
			fields map[string]any
		}{
			{"/v1/commands", commandFields(localapi.CommandCreateSession, localapi.CreateSessionPayload{Snapshot: snap})},
			{"/v1/commands", commandFields(localapi.CommandRequestAnalysis, localapi.RequestAnalysisPayload{AnalysisID: "a1"})},
			{"/v1/commands", commandFields(localapi.CommandCancelJob, localapi.JobPayload{JobID: "job-1"})},
			{"/v1/commands", commandFields(localapi.CommandResumeJob, localapi.JobPayload{JobID: "job-1"})},
			{"/v1/commands", commandFields(localapi.CommandRecordDecision, localapi.DecisionPayload{NodeID: "n1", Status: "human_review", Snapshot: snap})},
			{"/v1/commands", commandFields(localapi.CommandRecordVisit, localapi.VisitPayload{NodeID: "n1", Kind: engine.VisitVisited, Snapshot: snap})},
			{"/v1/commands", commandFields(localapi.CommandRecordFeedback, localapi.FeedbackPayload{TargetID: "n1", Verdict: engine.FeedbackCorrect, Snapshot: snap})},
			{"/v1/commands", commandFields(localapi.CommandUpdateSnapshot, localapi.UpdateSnapshotPayload{Snapshot: snap})},
			{"/v1/commands", commandFields(localapi.CommandProposeDecision, localapi.DecisionPayload{NodeID: "n1", Status: "proposed", Snapshot: snap})},
			{"/v1/queries", map[string]any{"sessionId": "sess-1", "kind": localapi.QueryGetSession}},
			{"/v1/queries", map[string]any{"sessionId": "sess-1", "kind": localapi.QueryGetJob, "payload": localapi.JobPayload{JobID: "job-1"}}},
			{"/v1/queries", map[string]any{"sessionId": "sess-1", "kind": localapi.QueryGetView, "payload": localapi.GetViewPayload{Lens: "risk"}, "limit": 10}},
			{"/v1/queries", map[string]any{"sessionId": "sess-1", "kind": localapi.QueryGetNode, "payload": localapi.GetNodePayload{NodeID: "n1"}}},
			{"/v1/queries", map[string]any{"sessionId": "sess-1", "kind": localapi.QueryGetEvidence, "payload": localapi.GetEvidencePayload{EvidenceID: "ev-1"}}},
			{"/v1/queries", map[string]any{"sessionId": "sess-1", "kind": localapi.QueryGetCoverage}},
		}
		for _, tc := range cases {
			before := f.count()
			rec := do(t, h, http.MethodPost, tc.path, humanToken, envelope(t, tc.fields), nil, nil)
			if rec.Code != http.StatusOK {
				t.Fatalf("%s %v status %d %s", tc.path, tc.fields["kind"], rec.Code, rec.Body.String())
			}
			if f.count() != before+1 {
				t.Fatalf("%v calls %d", tc.fields["kind"], f.count())
			}
			if f.last().req.Kind != kindString(tc.fields["kind"]) {
				t.Fatalf("kind = %s", f.last().req.Kind)
			}
		}

		unknown := commandFields(localapi.CommandRequestAnalysis, localapi.RequestAnalysisPayload{AnalysisID: "a1"})
		unknown["extra"] = true
		before := f.count()
		rec := do(t, h, http.MethodPost, "/v1/commands", humanToken, envelope(t, unknown), nil, nil)
		resp := decode(t, rec)
		if rec.Code != http.StatusBadRequest || resp.Error == nil || resp.Error.Code != localapi.CodeInvalidInput || f.count() != before {
			t.Fatalf("unknown field = %d %+v", rec.Code, resp.Error)
		}
		missing := commandFields(localapi.CommandRequestAnalysis, localapi.RequestAnalysisPayload{AnalysisID: "a1"})
		delete(missing, "sessionId")
		rec = do(t, h, http.MethodPost, "/v1/commands", humanToken, envelope(t, missing), nil, nil)
		resp = decode(t, rec)
		if rec.Code != http.StatusBadRequest || resp.Error == nil || resp.Error.Code != localapi.CodeInvalidInput || f.count() != before {
			t.Fatalf("missing session = %d %+v", rec.Code, resp.Error)
		}
		backup := commandFields(localapi.CommandRequestAnalysis, localapi.RequestAnalysisPayload{AnalysisID: "a1"})
		backup["kind"] = "backup"
		rec = do(t, h, http.MethodPost, "/v1/commands", humanToken, envelope(t, backup), nil, nil)
		resp = decode(t, rec)
		if rec.Code != http.StatusBadRequest || resp.Error == nil || resp.Error.Code != localapi.CodeUnsupported || f.count() != before {
			t.Fatalf("backup = %d %+v", rec.Code, resp.Error)
		}
	})

	t.Run("create_session_snapshot", func(t *testing.T) {
		f := &fakeServices{}
		h := newAPI(f)
		body := envelope(t, commandFields(localapi.CommandCreateSession, localapi.CreateSessionPayload{Snapshot: snap}))
		rec := do(t, h, http.MethodPost, "/v1/commands", humanToken, body, nil, nil)
		resp := decode(t, rec)
		if rec.Code != http.StatusOK || resp.Error != nil {
			t.Fatalf("create = %d %+v %s", rec.Code, resp.Error, rec.Body.String())
		}
		got := f.last()
		if got.req.SessionID != "" || got.req.CommandID != "cmd-1" {
			t.Fatalf("session %q command %q", got.req.SessionID, got.req.CommandID)
		}
		payload, ok := got.req.Payload.(localapi.CreateSessionPayload)
		if !ok {
			t.Fatalf("payload %#v", got.req.Payload)
		}
		if payload.Snapshot != snap {
			t.Fatalf("snapshot = %+v", payload.Snapshot)
		}
		if resp.Snapshot == nil || *resp.Snapshot != snap {
			t.Fatalf("response snapshot %+v", resp.Snapshot)
		}
	})

	t.Run("events_unsupported", func(t *testing.T) {
		f := &fakeServices{}
		h := newAPI(f)
		rec := do(t, h, http.MethodGet, "/v1/events", humanToken, nil, nil, nil)
		resp := decode(t, rec)
		if rec.Code != http.StatusNotFound || resp.Error == nil || resp.Error.Code != localapi.CodeUnsupported || f.count() != 0 {
			t.Fatalf("events = %d %+v", rec.Code, resp.Error)
		}
		if strings.Contains(rec.Header().Get("Content-Type"), "text/event-stream") {
			t.Fatal("event stream advertised")
		}
	})

	t.Run("deadline_before_dispatch", func(t *testing.T) {
		f := &fakeServices{}
		h := newAPI(f)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		body := envelope(t, commandFields(localapi.CommandRequestAnalysis, localapi.RequestAnalysisPayload{AnalysisID: "a1"}))
		rec := do(t, h, http.MethodPost, "/v1/commands", humanToken, body, ctx, nil)
		resp := decode(t, rec)
		if rec.Code != http.StatusRequestTimeout || resp.Error == nil || resp.Error.Code != localapi.CodeDeadline || !resp.Error.Retryable || f.count() != 0 {
			t.Fatalf("deadline = %d %+v calls %d", rec.Code, resp.Error, f.count())
		}
	})

	t.Run("loopback_only", func(t *testing.T) {
		f := &fakeServices{}
		h := newAPI(f)
		body := envelope(t, commandFields(localapi.CommandRequestAnalysis, localapi.RequestAnalysisPayload{AnalysisID: "a1"}))
		rec := do(t, h, http.MethodPost, "/v1/commands", humanToken, body, nil, func(r *http.Request) {
			r.RemoteAddr = "203.0.113.9:9"
		})
		resp := decode(t, rec)
		if rec.Code != http.StatusForbidden || resp.Error == nil || resp.Error.Code != localapi.CodeLoopback || f.count() != 0 {
			t.Fatalf("remote = %d %+v", rec.Code, resp.Error)
		}
	})

	t.Run("client_redirect_and_mismatch", func(t *testing.T) {
		var hits int
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits++
			http.Redirect(w, r, "/followed", http.StatusFound)
		}))
		defer srv.Close()
		port := mustPort(t, srv.URL)
		client := localapi.NewClient(localapi.Endpoint{
			Port:       port,
			Protocol:   localapi.ProtocolMajor,
			InstanceID: instanceID,
			Token:      "redirect-token-secret",
		}, &http.Client{})
		_, err := client.Call(context.Background(), localapi.Request{Op: localapi.OpHealth})
		if !errors.Is(err, localapi.ErrRedirect) {
			t.Fatalf("redirect err = %v", err)
		}
		if hits != 1 {
			t.Fatalf("redirect hops = %d", hits)
		}
		if strings.Contains(err.Error(), "redirect-token-secret") {
			t.Fatalf("token in redirect error %v", err)
		}

		dialed := 0
		mismatch := localapi.NewClient(localapi.Endpoint{
			Port:       port,
			Protocol:   localapi.ProtocolMajor + 1,
			InstanceID: instanceID,
			Token:      "mismatch-token-secret",
		}, &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			dialed++
			return nil, errors.New("dialed")
		})})
		_, err = mismatch.Call(context.Background(), localapi.Request{Op: localapi.OpHealth})
		var apiErr *localapi.Error
		if !errors.As(err, &apiErr) || apiErr.Code != localapi.CodeProtocolMismatch || dialed != 0 {
			t.Fatalf("mismatch err=%v dialed=%d", err, dialed)
		}
		if !strings.Contains(strings.ToLower(apiErr.SuggestedAction), "upgrade") || strings.Contains(err.Error(), "mismatch-token-secret") {
			t.Fatalf("mismatch error %v", err)
		}
	})

	t.Run("client_preserves_command", func(t *testing.T) {
		f := &fakeServices{result: localapi.Result{Data: map[string]string{"jobId": "job-7"}}}
		h := newAPI(f)
		var gotURL string
		wrapped := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotURL = r.URL.String()
			h.ServeHTTP(w, r)
		})
		srv := httptest.NewServer(wrapped)
		defer srv.Close()
		gv := int64(8)
		client := localapi.NewClient(localapi.Endpoint{
			Port:       mustPort(t, srv.URL),
			Protocol:   localapi.ProtocolMajor,
			InstanceID: instanceID,
			Token:      humanToken,
		}, nil)
		resp, err := client.Call(context.Background(), localapi.Request{
			Op:              localapi.OpCommand,
			CorrelationID:   "corr-rt",
			CommandID:       "cmd-rt",
			ExpectedVersion: version(1),
			SessionID:       "sess-1",
			Kind:            string(localapi.CommandRequestAnalysis),
			GraphVersion:    &gv,
			Snapshot:        &snap,
			Payload:         localapi.RequestAnalysisPayload{AnalysisID: "analysis-1"},
			AuthorKind:      string(review.AuthorHuman),
		})
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusOK || resp.Error != nil {
			t.Fatalf("round trip %+v", resp.Error)
		}
		if resp.CorrelationID != "corr-rt" || resp.Protocol != localapi.ProtocolMajor || resp.SchemaVersion != localapi.SchemaVersion {
			t.Fatalf("response identity %+v", resp)
		}
		if resp.GraphVersion == nil || *resp.GraphVersion != 8 || resp.Snapshot == nil || *resp.Snapshot != snap {
			t.Fatalf("version snapshot %+v %+v", resp.GraphVersion, resp.Snapshot)
		}
		var data struct {
			JobID string `json:"jobId"`
		}
		if err := json.Unmarshal(resp.Data, &data); err != nil || data.JobID != "job-7" {
			t.Fatalf("data %s err %v", resp.Data, err)
		}
		got := f.last()
		if got.req.CommandID != "cmd-rt" || got.actor.Kind != review.AuthorHuman || got.req.AuthorKind != "" {
			t.Fatalf("dispatched %+v %+v", got.actor, got.req)
		}
		payload, ok := got.req.Payload.(localapi.RequestAnalysisPayload)
		if !ok || payload.AnalysisID != "analysis-1" {
			t.Fatalf("payload %#v", got.req.Payload)
		}
		if strings.Contains(gotURL, humanToken) {
			t.Fatalf("token in url %s", gotURL)
		}
		ver := version(3)
		resp, err = client.Call(context.Background(), localapi.Request{
			Op:              localapi.OpCommand,
			CorrelationID:   "corr-rt-2",
			CommandID:       "cmd-rt",
			ExpectedVersion: ver,
			SessionID:       "sess-1",
			Kind:            string(localapi.CommandRequestAnalysis),
			Payload:         localapi.RequestAnalysisPayload{AnalysisID: "analysis-1"},
		})
		if err != nil || f.count() != 2 || f.last().req.CommandID != "cmd-rt" {
			t.Fatalf("retry command id err=%v count=%d", err, f.count())
		}
	})

	t.Run("client_single_attempt", func(t *testing.T) {
		var hits atomic.Int32
		started := make(chan struct{})
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			select {
			case <-started:
			default:
				close(started)
			}
			<-r.Context().Done()
		}))
		defer srv.Close()
		client := localapi.NewClient(localapi.Endpoint{
			Port:       mustPort(t, srv.URL),
			Protocol:   localapi.ProtocolMajor,
			InstanceID: instanceID,
			Token:      "timeout-token-secret",
		}, nil)
		ctx, cancel := context.WithCancel(context.Background())
		errCh := make(chan error, 1)
		go func() {
			_, err := client.Call(ctx, localapi.Request{Op: localapi.OpHealth})
			errCh <- err
		}()
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatal("request did not reach the server")
		}
		cancel()
		select {
		case err := <-errCh:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("err = %v", err)
			}
			if strings.Contains(err.Error(), "timeout-token-secret") {
				t.Fatalf("token in error %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("Call did not return after cancel")
		}
		if hits.Load() != 1 {
			t.Fatalf("attempts = %d", hits.Load())
		}
	})

	t.Run("agent_credential_for_mcp", func(t *testing.T) {
		creds := testCreds()
		if localapi.AgentCredential(creds) != agentToken || localapi.AgentCredential(creds) == humanToken {
			t.Fatal("MCP credential is not the agent channel")
		}
	})
}

func kinds[T ~string](items []T) []string {
	out := make([]string, len(items))
	for i, item := range items {
		out[i] = string(item)
	}
	return out
}

func kindString(v any) string {
	switch k := v.(type) {
	case localapi.CommandKind:
		return string(k)
	case localapi.QueryKind:
		return string(k)
	case string:
		return k
	default:
		return ""
	}
}

func mustPort(t *testing.T, raw string) int {
	t.Helper()
	i := strings.LastIndex(raw, ":")
	if i < 0 {
		t.Fatalf("url %s", raw)
	}
	port, err := strconv.Atoi(raw[i+1:])
	if err != nil {
		t.Fatal(err)
	}
	return port
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
