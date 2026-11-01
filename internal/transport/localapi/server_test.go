package localapi_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jedrz/changegraph/internal/analysis"
	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/presentation"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/transport/localapi"
	"github.com/jedrz/changegraph/internal/worker"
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

type stageCall struct {
	kind       localapi.CommandKind
	id         string
	version    *int64
	session    string
	payload    any
	corr       string
	token      string
	authorKind string
}

func postCall(t *testing.T, h http.Handler, c stageCall) localapi.Response {
	t.Helper()
	token := c.token
	if token == "" {
		token = humanToken
	}
	fields := commandFields(c.kind, c.payload)
	fields["commandId"] = c.id
	fields["correlationId"] = c.corr
	if c.session != "" {
		fields["sessionId"] = c.session
	}
	if c.version != nil {
		fields["expectedVersion"] = *c.version
	}
	if c.authorKind != "" {
		fields["authorKind"] = c.authorKind
	}
	if c.kind == localapi.CommandCreateSession {
		delete(fields, "sessionId")
		delete(fields, "expectedVersion")
	}
	rec := do(t, h, http.MethodPost, "/v1/commands", token, envelope(t, fields), nil, nil)
	return decode(t, rec)
}

func postQuery(t *testing.T, h http.Handler, token, corr, session string, kind localapi.QueryKind, payload any, limit int) localapi.Response {
	t.Helper()
	if token == "" {
		token = humanToken
	}
	fields := map[string]any{
		"correlationId": corr,
		"sessionId":     session,
		"kind":          kind,
	}
	if payload != nil {
		fields["payload"] = payload
	}
	if limit > 0 {
		fields["limit"] = limit
	}
	rec := do(t, h, http.MethodPost, "/v1/queries", token, envelope(t, fields), nil, nil)
	return decode(t, rec)
}

func assertOK(t *testing.T, resp localapi.Response) {
	t.Helper()
	if resp.StatusCode != http.StatusOK || resp.Error != nil {
		t.Fatalf("status %d error %+v data %s", resp.StatusCode, resp.Error, resp.Data)
	}
}

func assertCode(t *testing.T, resp localapi.Response, status int, code, actionPart string) {
	t.Helper()
	if resp.StatusCode != status || resp.Error == nil || resp.Error.Code != code || resp.Error.Retryable {
		t.Fatalf("status %d error %+v, want %d %s", resp.StatusCode, resp.Error, status, code)
	}
	if !strings.Contains(strings.ToLower(resp.Error.SuggestedAction), actionPart) {
		t.Fatalf("suggested action %q", resp.Error.SuggestedAction)
	}
}

func mustData[T any](t *testing.T, resp localapi.Response) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(resp.Data, &out); err != nil {
		t.Fatalf("data %s: %v", resp.Data, err)
	}
	return out
}

type cmdData struct {
	CommandID     string `json:"commandId"`
	CorrelationID string `json:"correlationId"`
	SessionID     string `json:"sessionId"`
	Version       int64  `json:"version"`
	JobID         string `json:"jobId"`
}

type decData struct {
	NodeID    string             `json:"nodeId"`
	Status    string             `json:"status"`
	ActorKind string             `json:"actorKind"`
	ActorID   string             `json:"actorId"`
	Snapshot  review.SnapshotRef `json:"snapshot"`
}

type fbData struct {
	TargetID  string             `json:"targetId"`
	Verdict   string             `json:"verdict"`
	ActorKind string             `json:"actorKind"`
	ActorID   string             `json:"actorId"`
	Snapshot  review.SnapshotRef `json:"snapshot"`
}

type sessData struct {
	SessionID string             `json:"sessionId"`
	Version   int64              `json:"version"`
	State     string             `json:"state"`
	Snapshot  review.SnapshotRef `json:"snapshot"`
	Decisions []decData          `json:"decisions"`
	Feedback  []fbData           `json:"feedback"`
	Visits    int                `json:"visits"`
}

type jobData struct {
	JobID      string `json:"jobId"`
	SessionID  string `json:"sessionId"`
	AnalysisID string `json:"analysisId"`
	State      string `json:"state"`
}

type covData struct {
	StrictCoverageLabel string `json:"strictCoverageLabel"`
	Denominator         int    `json:"denominator"`
	VisitedDistinct     int    `json:"visitedDistinct"`
}

type viewEntryData struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Provenance string `json:"provenance"`
}

type viewData struct {
	SessionID      string          `json:"sessionId"`
	GraphVersion   int64           `json:"graphVersion"`
	Lens           string          `json:"lens"`
	AllowedActions []string        `json:"allowedActions"`
	Entries        []viewEntryData `json:"entries"`
}

type sideData struct {
	Side string `json:"side"`
	Path string `json:"path"`
	Text string `json:"text"`
}

type evidenceData struct {
	ID      string    `json:"id"`
	Before  *sideData `json:"before"`
	After   *sideData `json:"after"`
	Diff    string    `json:"diff"`
	Outcome string    `json:"outcome"`
}

type stageBlob struct {
	side review.Side
	path string
	hash string
}

type stageSource struct {
	store         *engine.MemoryStore
	blobs         map[stageBlob][]byte
	checkout      []byte
	checkoutReads int
}

func (s *stageSource) LoadAggregate(ctx context.Context, id engine.SessionID) (engine.SessionAggregate, error) {
	if err := ctx.Err(); err != nil {
		return engine.SessionAggregate{}, err
	}
	return s.store.Load(ctx, id)
}

func (s *stageSource) AllowedActions(context.Context, engine.SessionAggregate) ([]string, error) {
	return []string{"record_decision"}, nil
}

func (s *stageSource) Read(ctx context.Context, ref review.SourceRef) (presentation.SnapshotBlob, error) {
	if err := ctx.Err(); err != nil {
		return presentation.SnapshotBlob{}, err
	}
	if ref.Side != review.SideBase && ref.Side != review.SideHead {
		s.checkoutReads++
		return presentation.SnapshotBlob{}, errors.New("checkout is outside the snapshot")
	}
	b, ok := s.blobs[stageBlob{side: ref.Side, path: ref.Path, hash: ref.ContentHash}]
	if !ok {
		return presentation.SnapshotBlob{}, errors.New("blob not in snapshot")
	}
	return presentation.SnapshotBlob{Side: ref.Side, Path: ref.Path, ContentHash: ref.ContentHash, Bytes: append([]byte(nil), b...)}, nil
}

type idleRunner struct{}

func (idleRunner) Run(context.Context, engine.AnalysisTask) (analysis.ValidatedFragment, error) {
	return analysis.ValidatedFragment{}, nil
}

func contentSHA(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func newStageAPI(t *testing.T, blobs map[stageBlob][]byte) (http.Handler, *engine.MemoryStore, *stageSource) {
	t.Helper()
	store := engine.NewMemoryStore()
	sched, err := engine.NewScheduler(engine.SchedulerOptions{
		MaxQueue:    8,
		MaxWorkers:  1,
		Runner:      idleRunner{},
		Checkpoints: engine.NewMemoryCheckpointStore(),
	})
	if err != nil {
		t.Fatal(err)
	}
	src := &stageSource{store: store, blobs: blobs, checkout: []byte("C")}
	views := presentation.New(src)
	h := localapi.NewHandler(localapi.NewDispatcher(engine.NewSessionService(store, sched), store, views), testCreds())
	return h, store, src
}

func loadSession(t *testing.T, h http.Handler, id, corr string) sessData {
	t.Helper()
	resp := postQuery(t, h, humanToken, corr, id, localapi.QueryGetSession, nil, 0)
	assertOK(t, resp)
	if resp.CorrelationID != corr {
		t.Fatalf("query correlation %s", resp.CorrelationID)
	}
	sess := mustData[sessData](t, resp)
	if sess.Decisions == nil || sess.Feedback == nil {
		t.Fatalf("null collections %+v", sess)
	}
	return sess
}

func TestT65Stage2(t *testing.T) {
	snap := stageSnapshot()

	t.Run("replay_version_and_snapshot", func(t *testing.T) {
		h, _, _ := newStageAPI(t, nil)
		created := postCall(t, h, stageCall{
			kind: localapi.CommandCreateSession, id: "create-1", corr: "corr-create",
			payload: localapi.CreateSessionPayload{Snapshot: snap},
		})
		assertOK(t, created)
		if created.CorrelationID != "corr-create" || created.Snapshot == nil || *created.Snapshot != snap {
			t.Fatalf("create response %+v snapshot %+v", created, created.Snapshot)
		}
		if created.GraphVersion == nil || *created.GraphVersion != 1 {
			t.Fatalf("graph version %+v", created.GraphVersion)
		}
		opened := mustData[cmdData](t, created)
		if opened.SessionID != "sess-create-1" || opened.Version != 1 || opened.CorrelationID != "corr-create" {
			t.Fatalf("create data %+v", opened)
		}
		replayCreate := postCall(t, h, stageCall{
			kind: localapi.CommandCreateSession, id: "create-1", corr: "corr-create-retry",
			payload: localapi.CreateSessionPayload{Snapshot: snap},
		})
		assertOK(t, replayCreate)
		if replayCreate.CorrelationID != "corr-create-retry" {
			t.Fatalf("retry envelope correlation %s", replayCreate.CorrelationID)
		}
		replayOpened := mustData[cmdData](t, replayCreate)
		if replayOpened.SessionID != opened.SessionID || replayOpened.Version != 1 || replayOpened.CorrelationID != "corr-create" {
			t.Fatalf("replayed create %+v", replayOpened)
		}
		sess := loadSession(t, h, opened.SessionID, "corr-get-1")
		if sess.Version != 1 || sess.State != string(engine.SessionCreated) || sess.Snapshot != snap || len(sess.Decisions) != 0 {
			t.Fatalf("session %+v", sess)
		}

		decision := localapi.DecisionPayload{NodeID: "n1", Status: "human_review", Reason: "checked", Snapshot: snap}
		first := postCall(t, h, stageCall{
			kind: localapi.CommandRecordDecision, id: "cmd-d", version: version(1), session: opened.SessionID,
			corr: "corr-d", payload: decision,
		})
		assertOK(t, first)
		if mustData[cmdData](t, first).Version != 2 || mustData[cmdData](t, first).CorrelationID != "corr-d" {
			t.Fatalf("decision %+v", mustData[cmdData](t, first))
		}
		second := postCall(t, h, stageCall{
			kind: localapi.CommandRecordDecision, id: "cmd-e", version: version(2), session: opened.SessionID,
			corr: "corr-e", payload: localapi.DecisionPayload{NodeID: "n2", Status: "human_review", Reason: "also", Snapshot: snap},
		})
		assertOK(t, second)
		lost := postCall(t, h, stageCall{
			kind: localapi.CommandRecordDecision, id: "cmd-d", version: version(1), session: opened.SessionID,
			corr: "corr-d-retry", payload: decision,
		})
		assertOK(t, lost)
		lostData := mustData[cmdData](t, lost)
		if lost.CorrelationID != "corr-d-retry" || lostData.CorrelationID != "corr-d" || lostData.Version != 2 {
			t.Fatalf("lost response envelope %s data %+v", lost.CorrelationID, lostData)
		}
		sess = loadSession(t, h, opened.SessionID, "corr-get-2")
		if sess.Version != 3 || len(sess.Decisions) != 2 || sess.Decisions[0].NodeID != "n1" || sess.Decisions[0].Snapshot != snap {
			t.Fatalf("after replay %+v", sess)
		}

		stale := postCall(t, h, stageCall{
			kind: localapi.CommandRecordDecision, id: "cmd-stale", version: version(1), session: opened.SessionID,
			corr: "corr-stale", payload: localapi.DecisionPayload{NodeID: "n3", Status: "human_review", Reason: "late", Snapshot: snap},
		})
		assertCode(t, stale, http.StatusConflict, localapi.CodeVersionConflict, "command id")
		if stale.CorrelationID != "corr-stale" {
			t.Fatalf("conflict correlation %s", stale.CorrelationID)
		}
		sess = loadSession(t, h, opened.SessionID, "corr-get-3")
		if sess.Version != 3 || len(sess.Decisions) != 2 {
			t.Fatalf("version conflict wrote %+v", sess)
		}

		clash := postCall(t, h, stageCall{
			kind: localapi.CommandRecordDecision, id: "cmd-d", version: version(3), session: opened.SessionID,
			corr: "corr-clash", payload: localapi.DecisionPayload{NodeID: "n9", Status: "human_review", Reason: "other", Snapshot: snap},
		})
		assertCode(t, clash, http.StatusConflict, localapi.CodeIdempotencyConflict, "command id")
		sess = loadSession(t, h, opened.SessionID, "corr-get-4")
		if len(sess.Decisions) != 2 || sess.Decisions[0].NodeID != "n1" {
			t.Fatalf("idempotency wrote %+v", sess.Decisions)
		}

		next := snap
		next.HeadSHA = "head-2"
		updated := postCall(t, h, stageCall{
			kind: localapi.CommandUpdateSnapshot, id: "cmd-u", version: version(3), session: opened.SessionID,
			corr: "corr-u", payload: localapi.UpdateSnapshotPayload{Snapshot: next},
		})
		assertOK(t, updated)
		if updated.Snapshot == nil || updated.Snapshot.HeadSHA != "head-2" || mustData[cmdData](t, updated).Version != 4 {
			t.Fatalf("update %+v data %+v", updated.Snapshot, mustData[cmdData](t, updated))
		}
		later := snap
		later.HeadSHA = "head-3"
		rejected := postCall(t, h, stageCall{
			kind: localapi.CommandUpdateSnapshot, id: "cmd-u2", version: version(3), session: opened.SessionID,
			corr: "corr-u2", payload: localapi.UpdateSnapshotPayload{Snapshot: later},
		})
		assertCode(t, rejected, http.StatusConflict, localapi.CodeVersionConflict, "command id")
		sess = loadSession(t, h, opened.SessionID, "corr-get-5")
		if sess.Version != 4 || sess.Snapshot.HeadSHA != "head-2" || len(sess.Decisions) != 2 || sess.Decisions[0].Snapshot != snap {
			t.Fatalf("snapshot overwrite %+v", sess)
		}
	})

	t.Run("agent_permissions", func(t *testing.T) {
		h, _, _ := newStageAPI(t, nil)
		opened := mustData[cmdData](t, postCall(t, h, stageCall{
			kind: localapi.CommandCreateSession, id: "create-agent", corr: "corr-ca",
			payload: localapi.CreateSessionPayload{Snapshot: snap},
		}))
		forged := postCall(t, h, stageCall{
			kind: localapi.CommandRecordDecision, id: "cmd-forge", version: version(1), session: opened.SessionID,
			corr: "corr-forge", token: agentToken, authorKind: string(review.AuthorHuman),
			payload: localapi.DecisionPayload{NodeID: "n1", Status: "human_review", Reason: "forged", Snapshot: snap},
		})
		assertCode(t, forged, http.StatusForbidden, localapi.CodeHumanActorRequired, "human")
		sess := loadSession(t, h, opened.SessionID, "corr-agent-get")
		if len(sess.Decisions) != 0 || sess.Version != 1 {
			t.Fatalf("forged decision stored %+v", sess)
		}
		human := postCall(t, h, stageCall{
			kind: localapi.CommandRecordDecision, id: "cmd-human", version: version(1), session: opened.SessionID,
			corr: "corr-human", payload: localapi.DecisionPayload{NodeID: "n1", Status: "human_review", Reason: "seen", Snapshot: snap},
		})
		assertOK(t, human)
		denied := postCall(t, h, stageCall{
			kind: localapi.CommandProposeDecision, id: "cmd-human-prop", version: version(2), session: opened.SessionID,
			corr: "corr-human-prop", payload: localapi.DecisionPayload{NodeID: "n1", Status: "proposed", Snapshot: snap},
		})
		assertCode(t, denied, http.StatusForbidden, localapi.CodeAgentActorRequired, "agent")
		proposed := postCall(t, h, stageCall{
			kind: localapi.CommandProposeDecision, id: "cmd-prop", version: version(2), session: opened.SessionID,
			corr: "corr-prop", token: agentToken, authorKind: string(review.AuthorHuman),
			payload: localapi.DecisionPayload{NodeID: "n1", Status: "human_review", Reason: "guess", Snapshot: snap},
		})
		assertOK(t, proposed)
		again := postCall(t, h, stageCall{
			kind: localapi.CommandProposeDecision, id: "cmd-prop", version: version(2), session: opened.SessionID,
			corr: "corr-prop-retry", token: agentToken,
			payload: localapi.DecisionPayload{NodeID: "n1", Status: "human_review", Reason: "guess", Snapshot: snap},
		})
		assertOK(t, again)
		if mustData[cmdData](t, again).Version != 3 || mustData[cmdData](t, again).CorrelationID != "corr-prop" {
			t.Fatalf("proposal replay %+v", mustData[cmdData](t, again))
		}
		sess = loadSession(t, h, opened.SessionID, "corr-agent-get-2")
		if sess.Version != 3 || len(sess.Decisions) != 2 {
			t.Fatalf("decisions %+v", sess)
		}
		if sess.Decisions[0].Status != "human_review" || sess.Decisions[0].ActorKind != string(review.AuthorHuman) || sess.Decisions[0].ActorID != localapi.HumanActorID {
			t.Fatalf("human decision %+v", sess.Decisions[0])
		}
		if sess.Decisions[1].Status != "proposed" || sess.Decisions[1].ActorKind != string(review.AuthorAgent) || sess.Decisions[1].ActorID != localapi.AgentActorID {
			t.Fatalf("proposal %+v", sess.Decisions[1])
		}
	})

	t.Run("analysis_status_and_replay", func(t *testing.T) {
		h, _, _ := newStageAPI(t, nil)
		opened := mustData[cmdData](t, postCall(t, h, stageCall{
			kind: localapi.CommandCreateSession, id: "create-job", corr: "corr-cj",
			payload: localapi.CreateSessionPayload{Snapshot: snap},
		}))
		srv := httptest.NewServer(h)
		t.Cleanup(srv.Close)
		client := localapi.NewClient(localapi.Endpoint{
			Port: mustPort(t, srv.URL), Protocol: localapi.ProtocolMajor, InstanceID: instanceID, Token: humanToken,
		}, nil)
		jobResp, err := client.Call(context.Background(), localapi.Request{
			Op: localapi.OpCommand, CorrelationID: "corr-job", CommandID: "cmd-job",
			ExpectedVersion: version(1), SessionID: opened.SessionID,
			Kind:    string(localapi.CommandRequestAnalysis),
			Payload: localapi.RequestAnalysisPayload{AnalysisID: "analysis-1"},
		})
		if err != nil {
			t.Fatal(err)
		}
		if jobResp.StatusCode != http.StatusOK || jobResp.Error != nil || jobResp.CorrelationID != "corr-job" {
			t.Fatalf("analysis %+v", jobResp.Error)
		}
		job := mustData[cmdData](t, jobResp)
		if job.JobID == "" || job.CorrelationID != "corr-job" || job.SessionID != opened.SessionID {
			t.Fatalf("job data %+v", job)
		}
		retry, err := client.Call(context.Background(), localapi.Request{
			Op: localapi.OpCommand, CorrelationID: "corr-job-retry", CommandID: "cmd-job",
			ExpectedVersion: version(9), SessionID: opened.SessionID,
			Kind:    string(localapi.CommandRequestAnalysis),
			Payload: localapi.RequestAnalysisPayload{AnalysisID: "analysis-1"},
		})
		if err != nil {
			t.Fatal(err)
		}
		if retry.StatusCode != http.StatusOK || retry.CorrelationID != "corr-job-retry" {
			t.Fatalf("analysis retry status %d corr %s err %+v", retry.StatusCode, retry.CorrelationID, retry.Error)
		}
		retried := mustData[cmdData](t, retry)
		if retried.JobID != job.JobID || retried.CorrelationID != "corr-job" || retried.Version != 1 {
			t.Fatalf("analysis replay %+v want job %s", retried, job.JobID)
		}
		clash := postCall(t, h, stageCall{
			kind: localapi.CommandRequestAnalysis, id: "cmd-job", version: version(1), session: opened.SessionID,
			corr: "corr-job-clash", payload: localapi.RequestAnalysisPayload{AnalysisID: "analysis-2"},
		})
		assertCode(t, clash, http.StatusConflict, localapi.CodeIdempotencyConflict, "command id")
		status := postQuery(t, h, humanToken, "corr-job-status", opened.SessionID, localapi.QueryGetJob, localapi.JobPayload{JobID: job.JobID}, 0)
		assertOK(t, status)
		gotJob := mustData[jobData](t, status)
		if gotJob.JobID != job.JobID || gotJob.AnalysisID != "analysis-1" || gotJob.State != string(engine.JobQueued) || gotJob.SessionID != opened.SessionID {
			t.Fatalf("job status %+v", gotJob)
		}
		cancelled := postCall(t, h, stageCall{
			kind: localapi.CommandCancelJob, id: "cmd-cancel", version: version(1), session: opened.SessionID,
			corr: "corr-cancel", payload: localapi.JobPayload{JobID: job.JobID},
		})
		assertOK(t, cancelled)
		status = postQuery(t, h, agentToken, "corr-job-cancelled", opened.SessionID, localapi.QueryGetJob, localapi.JobPayload{JobID: job.JobID}, 0)
		assertOK(t, status)
		if mustData[jobData](t, status).State != string(engine.JobCancelled) {
			t.Fatalf("cancelled %+v", mustData[jobData](t, status))
		}
		resumed := postCall(t, h, stageCall{
			kind: localapi.CommandResumeJob, id: "cmd-resume", version: version(1), session: opened.SessionID,
			corr: "corr-resume", payload: localapi.JobPayload{JobID: job.JobID},
		})
		assertCode(t, resumed, http.StatusConflict, localapi.CodeNoValidCheckpoint, "checkpoint")
		status = postQuery(t, h, humanToken, "corr-job-still", opened.SessionID, localapi.QueryGetJob, localapi.JobPayload{JobID: job.JobID}, 0)
		assertOK(t, status)
		if mustData[jobData](t, status).State != string(engine.JobCancelled) {
			t.Fatalf("resume changed job %+v", mustData[jobData](t, status))
		}
		missing := postQuery(t, h, humanToken, "corr-job-missing", opened.SessionID, localapi.QueryGetJob, localapi.JobPayload{JobID: "job-missing"}, 0)
		assertCode(t, missing, http.StatusNotFound, localapi.CodeJobNotFound, "job")
	})

	t.Run("feedback_and_coverage", func(t *testing.T) {
		h, _, _ := newStageAPI(t, nil)
		opened := mustData[cmdData](t, postCall(t, h, stageCall{
			kind: localapi.CommandCreateSession, id: "create-fb", corr: "corr-cf",
			payload: localapi.CreateSessionPayload{Snapshot: snap},
		}))
		feedback := localapi.FeedbackPayload{TargetID: "claim-1", Verdict: engine.FeedbackCorrect, Comment: "looks right", Snapshot: snap}
		saved := postCall(t, h, stageCall{
			kind: localapi.CommandRecordFeedback, id: "cmd-fb", version: version(1), session: opened.SessionID,
			corr: "corr-fb", payload: feedback,
		})
		assertOK(t, saved)
		replay := postCall(t, h, stageCall{
			kind: localapi.CommandRecordFeedback, id: "cmd-fb", version: version(1), session: opened.SessionID,
			corr: "corr-fb-retry", payload: feedback,
		})
		assertOK(t, replay)
		if mustData[cmdData](t, replay).CorrelationID != "corr-fb" || mustData[cmdData](t, replay).Version != 2 {
			t.Fatalf("feedback replay %+v", mustData[cmdData](t, replay))
		}
		rejected := postCall(t, h, stageCall{
			kind: localapi.CommandRecordFeedback, id: "cmd-fb-agent", version: version(2), session: opened.SessionID,
			corr: "corr-fb-agent", token: agentToken, authorKind: string(review.AuthorHuman),
			payload: feedback,
		})
		assertCode(t, rejected, http.StatusForbidden, localapi.CodeHumanActorRequired, "human")
		visit := localapi.VisitPayload{NodeID: "n1", Kind: engine.VisitVisited, Depth: "file", Snapshot: snap}
		visited := postCall(t, h, stageCall{
			kind: localapi.CommandRecordVisit, id: "cmd-vis", version: version(2), session: opened.SessionID,
			corr: "corr-vis", payload: visit,
		})
		assertOK(t, visited)
		replayVisit := postCall(t, h, stageCall{
			kind: localapi.CommandRecordVisit, id: "cmd-vis", version: version(9), session: opened.SessionID,
			corr: "corr-vis-retry", payload: visit,
		})
		assertOK(t, replayVisit)
		sess := loadSession(t, h, opened.SessionID, "corr-fb-get")
		if len(sess.Feedback) != 1 || sess.Visits != 1 || sess.Version != 3 {
			t.Fatalf("feedback session %+v", sess)
		}
		if sess.Feedback[0].TargetID != "claim-1" || sess.Feedback[0].Verdict != string(engine.FeedbackCorrect) || sess.Feedback[0].ActorKind != string(review.AuthorHuman) || sess.Feedback[0].ActorID != localapi.HumanActorID || sess.Feedback[0].Snapshot != snap {
			t.Fatalf("feedback %+v", sess.Feedback[0])
		}
		coverage := postQuery(t, h, humanToken, "corr-cov", opened.SessionID, localapi.QueryGetCoverage, nil, 0)
		assertOK(t, coverage)
		cov := mustData[covData](t, coverage)
		if cov.StrictCoverageLabel != "N/A" || cov.Denominator != 0 || cov.VisitedDistinct != 1 {
			t.Fatalf("coverage %+v", cov)
		}
	})

	t.Run("evidence_and_view", func(t *testing.T) {
		evSnap := review.SnapshotRef{RepoID: "repo", BaseSHA: "base-sha", HeadSHA: "head-sha"}
		base, head := []byte("A"), []byte("B")
		baseHash, headHash := contentSHA(base), contentSHA(head)
		blobs := map[stageBlob][]byte{
			{side: review.SideBase, path: "Pay.java", hash: baseHash}: base,
			{side: review.SideHead, path: "Pay.java", hash: headHash}: head,
		}
		h, store, src := newStageAPI(t, blobs)
		_, err := store.Commit(context.Background(), engine.Mutation{
			Session: engine.SessionAggregate{
				ID: "sess-ev", Version: 1, State: engine.SessionCreated, Snapshot: evSnap,
				Graph: review.Graph{
					SchemaVersion: "1.0", GraphID: "g-evidence", Snapshot: evSnap,
					Nodes: []review.Node{
						{
							ID: "n-pay", Type: review.NodeTypeChange, Title: "Pay",
							Provenance: review.Provenance{Status: review.StatusUnknown, SchemaVersion: "1.0"},
						},
						{
							ID: "ev-pay", Type: review.NodeTypeEvidence, Subtype: string(review.OutcomeFailed), Title: "PayTest",
							Before: &review.SourceRef{Snapshot: evSnap, Side: review.SideBase, Path: "Pay.java", ContentHash: baseHash},
							After:  &review.SourceRef{Snapshot: evSnap, Side: review.SideHead, Path: "Pay.java", ContentHash: headHash},
						},
					},
				},
			},
			ExpectedVersion: 0, CommandID: "seed-ev", PayloadHash: "seed-ev",
			Result: engine.CommandResult{CommandID: "seed-ev", Version: 1},
		})
		if err != nil {
			t.Fatal(err)
		}
		nodeResp := postQuery(t, h, humanToken, "corr-node", "sess-ev", localapi.QueryGetNode, localapi.GetNodePayload{NodeID: "n-pay"}, 0)
		assertOK(t, nodeResp)
		var node struct {
			ID         string `json:"id"`
			Type       string `json:"type"`
			Title      string `json:"title"`
			Provenance struct {
				Status string `json:"status"`
			} `json:"provenance"`
		}
		if err := json.Unmarshal(nodeResp.Data, &node); err != nil {
			t.Fatal(err)
		}
		if node.ID != "n-pay" || node.Type != string(review.NodeTypeChange) || node.Title != "Pay" || node.Provenance.Status != string(review.StatusUnknown) {
			t.Fatalf("node %+v", node)
		}
		viewResp := postQuery(t, h, agentToken, "corr-view", "sess-ev", localapi.QueryGetView, localapi.GetViewPayload{Lens: "goal", FocusID: "n-pay"}, 10)
		assertOK(t, viewResp)
		if viewResp.GraphVersion == nil || *viewResp.GraphVersion != 1 || viewResp.Snapshot == nil || *viewResp.Snapshot != evSnap {
			t.Fatalf("view envelope version %+v snapshot %+v", viewResp.GraphVersion, viewResp.Snapshot)
		}
		view := mustData[viewData](t, viewResp)
		if view.SessionID != "sess-ev" || view.Lens != "goal" || view.GraphVersion != 1 || len(view.AllowedActions) != 1 || view.AllowedActions[0] != "record_decision" {
			t.Fatalf("view %+v", view)
		}
		if len(view.Entries) != 1 || view.Entries[0].ID != "n-pay" || view.Entries[0].Title != "Pay" || view.Entries[0].Provenance != string(review.StatusUnknown) {
			t.Fatalf("entries %+v", view.Entries)
		}
		evResp := postQuery(t, h, humanToken, "corr-ev", "sess-ev", localapi.QueryGetEvidence, localapi.GetEvidencePayload{EvidenceID: "ev-pay"}, 0)
		assertOK(t, evResp)
		ev := mustData[evidenceData](t, evResp)
		if ev.ID != "ev-pay" || ev.Outcome != string(review.OutcomeFailed) || ev.Diff != "--- BASE\n+++ HEAD\n-A\n+B\n" {
			t.Fatalf("evidence %+v", ev)
		}
		if ev.Before == nil || ev.After == nil || ev.Before.Text != "A" || ev.After.Text != "B" || ev.Before.Side != string(review.SideBase) || ev.After.Side != string(review.SideHead) || ev.Before.Path != "Pay.java" {
			t.Fatalf("sides %+v %+v", ev.Before, ev.After)
		}
		if ev.Before.Text == string(src.checkout) || ev.After.Text == string(src.checkout) || src.checkoutReads != 0 {
			t.Fatalf("checkout reads %d before %q after %q", src.checkoutReads, ev.Before.Text, ev.After.Text)
		}
		missing := postQuery(t, h, humanToken, "corr-ev-missing", "sess-ev", localapi.QueryGetEvidence, localapi.GetEvidencePayload{EvidenceID: "ev-missing"}, 0)
		assertCode(t, missing, http.StatusNotFound, localapi.CodeEvidenceNotFound, "evidence")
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

func TestLocalAPI(t *testing.T) {
	snap := stageSnapshot()

	t.Run("bad_token", func(t *testing.T) {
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
		if rec.Code != http.StatusUnauthorized || resp.Error == nil || resp.Error.Code != localapi.CodeUnauthorized || reader.n != 0 || f.count() != 0 {
			t.Fatalf("bad token status %d err %+v read %d calls %d", rec.Code, resp.Error, reader.n, f.count())
		}
		if strings.Contains(rec.Body.String(), "wrong-token-secret") {
			t.Fatalf("token leaked: %s", rec.Body.String())
		}
	})

	t.Run("protocol_mismatch", func(t *testing.T) {
		f := &fakeServices{}
		h := newAPI(f)
		fields := commandFields(localapi.CommandRequestAnalysis, localapi.RequestAnalysisPayload{AnalysisID: "a1"})
		fields["protocol"] = 99
		rec := do(t, h, http.MethodPost, "/v1/commands", humanToken, envelope(t, fields), nil, nil)
		resp := decode(t, rec)
		if rec.Code != http.StatusBadRequest || resp.Error == nil || resp.Error.Code != localapi.CodeProtocolMismatch || f.count() != 0 {
			t.Fatalf("mismatch status %d err %+v calls %d", rec.Code, resp.Error, f.count())
		}
		if !strings.Contains(strings.ToLower(resp.Error.SuggestedAction), "upgrade") {
			t.Fatalf("suggested action %q", resp.Error.SuggestedAction)
		}
	})

	t.Run("stale_version", func(t *testing.T) {
		h, _, _ := newStageAPI(t, nil)
		opened := mustData[cmdData](t, postCall(t, h, stageCall{
			kind: localapi.CommandCreateSession, id: "local-stale-create", corr: "corr-local-stale-create",
			payload: localapi.CreateSessionPayload{Snapshot: snap},
		}))
		first := postCall(t, h, stageCall{
			kind: localapi.CommandRecordDecision, id: "local-stale-d1", version: version(1), session: opened.SessionID,
			corr: "corr-local-stale-d1", payload: localapi.DecisionPayload{NodeID: "n1", Status: "human_review", Reason: "seen", Snapshot: snap},
		})
		assertOK(t, first)
		stale := postCall(t, h, stageCall{
			kind: localapi.CommandRecordDecision, id: "local-stale-d2", version: version(1), session: opened.SessionID,
			corr: "corr-local-stale-d2", payload: localapi.DecisionPayload{NodeID: "n2", Status: "human_review", Reason: "late", Snapshot: snap},
		})
		assertCode(t, stale, http.StatusConflict, localapi.CodeVersionConflict, "command id")
		sess := loadSession(t, h, opened.SessionID, "corr-local-stale-get")
		if sess.Version != 2 || len(sess.Decisions) != 1 || sess.Decisions[0].NodeID != "n1" {
			t.Fatalf("stale write %+v", sess)
		}
	})

	t.Run("lost_response_dedup", func(t *testing.T) {
		h, _, _ := newStageAPI(t, nil)
		opened := mustData[cmdData](t, postCall(t, h, stageCall{
			kind: localapi.CommandCreateSession, id: "local-lost-create", corr: "corr-local-lost-create",
			payload: localapi.CreateSessionPayload{Snapshot: snap},
		}))
		decision := localapi.DecisionPayload{NodeID: "n1", Status: "human_review", Reason: "checked", Snapshot: snap}
		first := postCall(t, h, stageCall{
			kind: localapi.CommandRecordDecision, id: "local-lost-d", version: version(1), session: opened.SessionID,
			corr: "corr-local-lost-d", payload: decision,
		})
		assertOK(t, first)
		lost := postCall(t, h, stageCall{
			kind: localapi.CommandRecordDecision, id: "local-lost-d", version: version(1), session: opened.SessionID,
			corr: "corr-local-lost-retry", payload: decision,
		})
		assertOK(t, lost)
		replayed := mustData[cmdData](t, lost)
		if lost.CorrelationID != "corr-local-lost-retry" || replayed.CorrelationID != "corr-local-lost-d" || replayed.Version != 2 {
			t.Fatalf("lost response %+v data %+v", lost.CorrelationID, replayed)
		}
		sess := loadSession(t, h, opened.SessionID, "corr-local-lost-get")
		if sess.Version != 2 || len(sess.Decisions) != 1 {
			t.Fatalf("dedup stored %+v", sess)
		}
	})

	t.Run("cancel_deadline", func(t *testing.T) {
		f := &fakeServices{}
		h := newAPI(f)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		body := envelope(t, commandFields(localapi.CommandRequestAnalysis, localapi.RequestAnalysisPayload{AnalysisID: "a1"}))
		rec := do(t, h, http.MethodPost, "/v1/commands", humanToken, body, ctx, nil)
		resp := decode(t, rec)
		if rec.Code != http.StatusRequestTimeout || resp.Error == nil || resp.Error.Code != localapi.CodeDeadline || !resp.Error.Retryable || f.count() != 0 {
			t.Fatalf("deadline status %d err %+v calls %d", rec.Code, resp.Error, f.count())
		}

		api, _, _ := newStageAPI(t, nil)
		opened := mustData[cmdData](t, postCall(t, api, stageCall{
			kind: localapi.CommandCreateSession, id: "local-cancel-create", corr: "corr-local-cancel-create",
			payload: localapi.CreateSessionPayload{Snapshot: snap},
		}))
		job := mustData[cmdData](t, postCall(t, api, stageCall{
			kind: localapi.CommandRequestAnalysis, id: "local-cancel-job", version: version(1), session: opened.SessionID,
			corr: "corr-local-cancel-job", payload: localapi.RequestAnalysisPayload{AnalysisID: "analysis-1"},
		}))
		if job.JobID == "" {
			t.Fatal("analysis returned no job")
		}
		cancelled := postCall(t, api, stageCall{
			kind: localapi.CommandCancelJob, id: "local-cancel", version: version(1), session: opened.SessionID,
			corr: "corr-local-cancel", payload: localapi.JobPayload{JobID: job.JobID},
		})
		assertOK(t, cancelled)
		status := postQuery(t, api, humanToken, "corr-local-cancel-status", opened.SessionID, localapi.QueryGetJob, localapi.JobPayload{JobID: job.JobID}, 0)
		assertOK(t, status)
		if mustData[jobData](t, status).State != string(engine.JobCancelled) {
			t.Fatalf("cancelled job %+v", mustData[jobData](t, status))
		}
	})

	t.Run("feedback_evidence", func(t *testing.T) {
		h, _, _ := newStageAPI(t, nil)
		opened := mustData[cmdData](t, postCall(t, h, stageCall{
			kind: localapi.CommandCreateSession, id: "local-fb-create", corr: "corr-local-fb-create",
			payload: localapi.CreateSessionPayload{Snapshot: snap},
		}))
		feedback := localapi.FeedbackPayload{TargetID: "claim-1", Verdict: engine.FeedbackCorrect, Comment: "looks right", Snapshot: snap}
		saved := postCall(t, h, stageCall{
			kind: localapi.CommandRecordFeedback, id: "local-fb", version: version(1), session: opened.SessionID,
			corr: "corr-local-fb", payload: feedback,
		})
		assertOK(t, saved)
		replay := postCall(t, h, stageCall{
			kind: localapi.CommandRecordFeedback, id: "local-fb", version: version(1), session: opened.SessionID,
			corr: "corr-local-fb-retry", payload: feedback,
		})
		assertOK(t, replay)
		if mustData[cmdData](t, replay).CorrelationID != "corr-local-fb" || mustData[cmdData](t, replay).Version != 2 {
			t.Fatalf("feedback replay %+v", mustData[cmdData](t, replay))
		}
		sessResp := postQuery(t, h, humanToken, "corr-local-fb-get", opened.SessionID, localapi.QueryGetSession, nil, 0)
		assertOK(t, sessResp)
		var sess struct {
			Version  int64 `json:"version"`
			Feedback []struct {
				TargetID  string             `json:"targetId"`
				Verdict   string             `json:"verdict"`
				Comment   string             `json:"comment"`
				ActorKind string             `json:"actorKind"`
				ActorID   string             `json:"actorId"`
				Snapshot  review.SnapshotRef `json:"snapshot"`
			} `json:"feedback"`
		}
		if err := json.Unmarshal(sessResp.Data, &sess); err != nil {
			t.Fatal(err)
		}
		if sess.Version != 2 || len(sess.Feedback) != 1 {
			t.Fatalf("feedback session %+v", sess)
		}
		got := sess.Feedback[0]
		if got.TargetID != "claim-1" || got.Verdict != string(engine.FeedbackCorrect) || got.Comment != "looks right" || got.ActorKind != string(review.AuthorHuman) || got.ActorID != localapi.HumanActorID || got.Snapshot != snap {
			t.Fatalf("feedback %+v", got)
		}

		evSnap := review.SnapshotRef{RepoID: "repo", BaseSHA: "base-sha", HeadSHA: "head-sha"}
		base, head := []byte("A"), []byte("B")
		baseHash, headHash := contentSHA(base), contentSHA(head)
		blobs := map[stageBlob][]byte{
			{side: review.SideBase, path: "Pay.java", hash: baseHash}: base,
			{side: review.SideHead, path: "Pay.java", hash: headHash}: head,
		}
		evAPI, store, src := newStageAPI(t, blobs)
		_, err := store.Commit(context.Background(), engine.Mutation{
			Session: engine.SessionAggregate{
				ID: "sess-local-ev", Version: 1, State: engine.SessionCreated, Snapshot: evSnap,
				Graph: review.Graph{
					SchemaVersion: "1.0", GraphID: "g-local-evidence", Snapshot: evSnap,
					Nodes: []review.Node{{
						ID: "ev-pay", Type: review.NodeTypeEvidence, Subtype: string(review.OutcomeFailed), Title: "PayTest",
						Before: &review.SourceRef{Snapshot: evSnap, Side: review.SideBase, Path: "Pay.java", ContentHash: baseHash},
						After:  &review.SourceRef{Snapshot: evSnap, Side: review.SideHead, Path: "Pay.java", ContentHash: headHash},
					}},
				},
			},
			ExpectedVersion: 0, CommandID: "seed-local-ev", PayloadHash: "seed-local-ev",
			Result: engine.CommandResult{CommandID: "seed-local-ev", Version: 1},
		})
		if err != nil {
			t.Fatal(err)
		}
		evResp := postQuery(t, evAPI, humanToken, "corr-local-ev", "sess-local-ev", localapi.QueryGetEvidence, localapi.GetEvidencePayload{EvidenceID: "ev-pay"}, 0)
		assertOK(t, evResp)
		ev := mustData[evidenceData](t, evResp)
		if ev.ID != "ev-pay" || ev.Outcome != string(review.OutcomeFailed) || ev.Diff != "--- BASE\n+++ HEAD\n-A\n+B\n" {
			t.Fatalf("evidence %+v", ev)
		}
		if ev.Before == nil || ev.After == nil || ev.Before.Text != "A" || ev.After.Text != "B" || ev.Before.Side != string(review.SideBase) || ev.After.Side != string(review.SideHead) || ev.Before.Path != "Pay.java" {
			t.Fatalf("sides %+v %+v", ev.Before, ev.After)
		}
		if src.checkoutReads != 0 {
			t.Fatalf("checkout reads %d", src.checkoutReads)
		}
		missing := postQuery(t, evAPI, humanToken, "corr-local-ev-missing", "sess-local-ev", localapi.QueryGetEvidence, localapi.GetEvidencePayload{EvidenceID: "ev-missing"}, 0)
		assertCode(t, missing, http.StatusNotFound, localapi.CodeEvidenceNotFound, "evidence")
	})

	t.Run("agent_human_forgery", func(t *testing.T) {
		h, _, _ := newStageAPI(t, nil)
		opened := mustData[cmdData](t, postCall(t, h, stageCall{
			kind: localapi.CommandCreateSession, id: "local-forge-create", corr: "corr-local-forge-create",
			payload: localapi.CreateSessionPayload{Snapshot: snap},
		}))
		forged := postCall(t, h, stageCall{
			kind: localapi.CommandRecordDecision, id: "local-forge", version: version(1), session: opened.SessionID,
			corr: "corr-local-forge", token: agentToken, authorKind: string(review.AuthorHuman),
			payload: localapi.DecisionPayload{NodeID: "n1", Status: "human_review", Reason: "forged", Snapshot: snap},
		})
		assertCode(t, forged, http.StatusForbidden, localapi.CodeHumanActorRequired, "human")
		sess := loadSession(t, h, opened.SessionID, "corr-local-forge-get")
		if len(sess.Decisions) != 0 || sess.Version != 1 {
			t.Fatalf("forged decision stored %+v", sess)
		}
		if sess.Decisions != nil && len(sess.Decisions) > 0 && sess.Decisions[0].ActorKind == string(review.AuthorHuman) {
			t.Fatal("agent credential was stored as a human actor")
		}
	})
}

func TestT65Stage3(t *testing.T) {
	bin := buildWorkerBinary(t)
	dir := t.TempDir()
	var pids []int
	t.Cleanup(func() {
		for _, pid := range pids {
			proc, err := os.FindProcess(pid)
			if err != nil {
				continue
			}
			_ = proc.Kill()
		}
	})

	first := runConnect(t, bin, dir)
	second := runConnect(t, bin, dir)
	if first.Port != second.Port || first.InstanceID != second.InstanceID || first.Protocol != second.Protocol {
		t.Fatalf("two writers: %+v %+v", first, second)
	}
	pid := noteWorkerPID(t, dir, &pids)
	if pid2 := noteWorkerPID(t, dir, nil); pid2 != pid {
		t.Fatalf("second client changed writer pid %d to %d", pid, pid2)
	}
	if files := databaseFiles(t, dir); len(files) != 1 || filepath.Base(files[0]) != "sessions.db" {
		t.Fatalf("databases = %v", files)
	}
	held, err := worker.LockHeld(dir)
	if err != nil || !held {
		t.Fatalf("lock held %v %v", held, err)
	}

	human := readWorkerToken(t, dir, first.Credentials.Human)
	agent := readWorkerToken(t, dir, first.Credentials.Agent)
	if human == "" || agent == "" || human == agent {
		t.Fatal("human and agent credentials are not distinct")
	}
	assertCredentialPrivate(t, dir, human, agent)

	health := workerCall(t, first, human, localapi.Request{Op: localapi.OpHealth})
	if !health.Ready || health.Protocol != localapi.ProtocolMajor || health.InstanceID != first.InstanceID {
		t.Fatalf("health %+v", health)
	}
	status, body := fetchWorker(t, first.Port, "not-the-worker-token", http.MethodGet, "/v1/health", nil)
	if status != http.StatusUnauthorized || !bytes.Contains(body, []byte(localapi.CodeUnauthorized)) || bytes.Contains(body, []byte("not-the-worker-token")) {
		t.Fatalf("bad token status %d body %s", status, body)
	}

	snap := stageSnapshot()
	mismatch := workerCall(t, first, human, localapi.Request{
		Op: localapi.OpCommand, Protocol: 99, CorrelationID: "corr-proto", CommandID: "cmd-proto",
		Kind: string(localapi.CommandCreateSession), Payload: localapi.CreateSessionPayload{Snapshot: snap},
	})
	if mismatch.StatusCode != http.StatusBadRequest || mismatch.Error == nil || mismatch.Error.Code != localapi.CodeProtocolMismatch {
		t.Fatalf("protocol %+v", mismatch.Error)
	}

	created := workerCall(t, first, human, localapi.Request{
		Op: localapi.OpCommand, CorrelationID: "corr-create", CommandID: "create-proc",
		Kind: string(localapi.CommandCreateSession), Payload: localapi.CreateSessionPayload{Snapshot: snap},
	})
	if created.StatusCode != http.StatusOK || created.Error != nil {
		t.Fatalf("create status %d err %+v", created.StatusCode, created.Error)
	}
	opened := mustData[cmdData](t, created)
	if opened.SessionID != "sess-create-proc" || opened.Version != 1 || created.Snapshot == nil || *created.Snapshot != snap {
		t.Fatalf("create %+v snapshot %+v", opened, created.Snapshot)
	}
	sess := workerSession(t, first, human, opened.SessionID, "corr-get")
	if sess.Version != 1 || sess.State != string(engine.SessionCreated) || sess.Snapshot != snap || len(sess.Decisions) != 0 {
		t.Fatalf("session %+v", sess)
	}
	view := workerCall(t, first, human, localapi.Request{
		Op: localapi.OpQuery, CorrelationID: "corr-view", SessionID: opened.SessionID,
		Kind: string(localapi.QueryGetView), Payload: localapi.GetViewPayload{Lens: "goal"}, Limit: 10,
	})
	if view.StatusCode != http.StatusOK || view.Error != nil || view.Snapshot == nil || *view.Snapshot != snap {
		t.Fatalf("view status %d err %+v snapshot %+v", view.StatusCode, view.Error, view.Snapshot)
	}
	gotView := mustData[viewData](t, view)
	if gotView.SessionID != opened.SessionID || gotView.Lens != "goal" || gotView.GraphVersion != 1 {
		t.Fatalf("view %+v", gotView)
	}

	forged := workerCall(t, first, agent, localapi.Request{
		Op: localapi.OpCommand, CorrelationID: "corr-forge", CommandID: "cmd-forge",
		ExpectedVersion: version(1), SessionID: opened.SessionID, AuthorKind: string(review.AuthorHuman),
		Kind:    string(localapi.CommandRecordDecision),
		Payload: localapi.DecisionPayload{NodeID: "n1", Status: "human_review", Reason: "forged", Snapshot: snap},
	})
	if forged.StatusCode != http.StatusForbidden || forged.Error == nil || forged.Error.Code != localapi.CodeHumanActorRequired {
		t.Fatalf("forgery %+v", forged.Error)
	}
	sess = workerSession(t, first, human, opened.SessionID, "corr-forge-get")
	if len(sess.Decisions) != 0 || sess.Version != 1 {
		t.Fatalf("forged decision stored %+v", sess)
	}

	jobResp := workerCall(t, first, human, localapi.Request{
		Op: localapi.OpCommand, CorrelationID: "corr-job", CommandID: "cmd-job",
		ExpectedVersion: version(1), SessionID: opened.SessionID,
		Kind:    string(localapi.CommandRequestAnalysis),
		Payload: localapi.RequestAnalysisPayload{AnalysisID: "analysis-proc"},
	})
	if jobResp.StatusCode != http.StatusOK || jobResp.Error != nil {
		t.Fatalf("analysis status %d err %+v", jobResp.StatusCode, jobResp.Error)
	}
	job := mustData[cmdData](t, jobResp)
	if job.JobID == "" || job.SessionID != opened.SessionID {
		t.Fatalf("job %+v", job)
	}
	state := waitJobState(t, first, human, opened.SessionID, job.JobID)
	if state != string(engine.JobFailed) {
		t.Fatalf("job %s state %s, want %s", job.JobID, state, engine.JobFailed)
	}

	replay := workerCall(t, first, human, localapi.Request{
		Op: localapi.OpCommand, CorrelationID: "corr-create-retry", CommandID: "create-proc",
		Kind: string(localapi.CommandCreateSession), Payload: localapi.CreateSessionPayload{Snapshot: snap},
	})
	if replay.StatusCode != http.StatusOK || replay.Error != nil {
		t.Fatalf("replay status %d err %+v", replay.StatusCode, replay.Error)
	}
	replayed := mustData[cmdData](t, replay)
	if replayed.SessionID != opened.SessionID || replayed.Version != 1 || replay.CorrelationID != "corr-create-retry" {
		t.Fatalf("replay %+v envelope %s", replayed, replay.CorrelationID)
	}
	if files := databaseFiles(t, dir); len(files) != 1 {
		t.Fatalf("query opened another database: %v", files)
	}

	stopWorker(t, dir, pid)
	restarted := runConnect(t, bin, dir)
	newPID := noteWorkerPID(t, dir, &pids)
	if newPID == pid {
		t.Fatalf("restart reused pid %d", pid)
	}
	if restarted.InstanceID == "" || restarted.Port <= 0 {
		t.Fatalf("restart endpoint %+v", restarted)
	}
	if files := databaseFiles(t, dir); len(files) != 1 || filepath.Base(files[0]) != "sessions.db" {
		t.Fatalf("restart databases %v", files)
	}
	human = readWorkerToken(t, dir, restarted.Credentials.Human)
	restored := workerSession(t, restarted, human, opened.SessionID, "corr-restored")
	if restored.Version != 1 || restored.Snapshot != snap || restored.State != string(engine.SessionCreated) {
		t.Fatalf("restored session %+v", restored)
	}
	again := workerCall(t, restarted, human, localapi.Request{
		Op: localapi.OpCommand, CorrelationID: "corr-create-after-restart", CommandID: "create-proc",
		Kind: string(localapi.CommandCreateSession), Payload: localapi.CreateSessionPayload{Snapshot: snap},
	})
	if again.StatusCode != http.StatusOK || again.Error != nil {
		t.Fatalf("restart replay status %d err %+v", again.StatusCode, again.Error)
	}
	if mustData[cmdData](t, again).SessionID != opened.SessionID || mustData[cmdData](t, again).Version != 1 {
		t.Fatalf("restart replay %+v", mustData[cmdData](t, again))
	}
}

func buildWorkerBinary(t *testing.T) string {
	t.Helper()
	root := moduleRoot(t)
	bin := filepath.Join(t.TempDir(), "changegraph.exe")
	cmd := exec.Command("go", "build", "-o", bin, "./cmd/changegraph")
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("build worker: %v\n%s", err, out)
	}
	return bin
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("no caller")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatal(err)
	}
	return root
}

func runConnect(t *testing.T, bin, dir string) worker.Endpoint {
	t.Helper()
	cmd := exec.Command(bin)
	cmd.Env = setTestEnv(os.Environ(), "CHANGEGRAPH_WORKER_MODE", "connect")
	cmd.Env = setTestEnv(cmd.Env, "CHANGEGRAPH_STATE_DIR", dir)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("connect: %v\nstderr:\n%s\nstdout:\n%s\nlog:\n%s", err, stderr.String(), stdout.String(), workerLog(dir))
	}
	var ep worker.Endpoint
	if err := json.Unmarshal(stdout.Bytes(), &ep); err != nil {
		t.Fatalf("endpoint: %v\n%s", err, stdout.String())
	}
	if ep.Port <= 0 || ep.InstanceID == "" || ep.Protocol != worker.ProtocolMajor {
		t.Fatalf("endpoint %+v", ep)
	}
	return ep
}

func setTestEnv(env []string, key, val string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env)+1)
	for _, entry := range env {
		if strings.HasPrefix(entry, prefix) {
			continue
		}
		out = append(out, entry)
	}
	return append(out, prefix+val)
}

func noteWorkerPID(t *testing.T, dir string, pids *[]int) int {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(dir, "discovery.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		PID int `json:"pid"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.PID <= 1 {
		t.Fatalf("pid %d", doc.PID)
	}
	if pids != nil {
		*pids = append(*pids, doc.PID)
	}
	return doc.PID
}

func databaseFiles(t *testing.T, dir string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.db"))
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func readWorkerToken(t *testing.T, dir, name string) string {
	t.Helper()
	if name == "" || strings.Contains(name, "..") || strings.ContainsAny(name, `/\`) {
		t.Fatalf("credential ref %q", name)
	}
	body, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(body))
}

func assertCredentialPrivate(t *testing.T, dir, human, agent string) {
	t.Helper()
	disc, err := os.ReadFile(filepath.Join(dir, "discovery.json"))
	if err != nil {
		t.Fatal(err)
	}
	logBody := workerLog(dir)
	if bytes.Contains(disc, []byte(human)) || bytes.Contains(disc, []byte(agent)) {
		t.Fatal("discovery contains a credential")
	}
	if !bytes.Contains(logBody, []byte("argv")) {
		t.Fatalf("worker log has no argv: %s", logBody)
	}
	if bytes.Contains(logBody, []byte(human)) || bytes.Contains(logBody, []byte(agent)) {
		t.Fatal("credential was written to the worker log")
	}
}

func workerLog(dir string) []byte {
	body, _ := os.ReadFile(filepath.Join(dir, "worker.log"))
	return body
}

func workerCall(t *testing.T, ep worker.Endpoint, token string, req localapi.Request) localapi.Response {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client := localapi.NewClient(localapi.Endpoint{
		Port: ep.Port, Protocol: ep.Protocol, InstanceID: ep.InstanceID, Token: token,
	}, nil)
	resp, err := client.Call(ctx, req)
	if err != nil {
		t.Fatalf("call %s: %v", req.Kind, err)
	}
	return resp
}

func workerSession(t *testing.T, ep worker.Endpoint, token, id, corr string) sessData {
	t.Helper()
	resp := workerCall(t, ep, token, localapi.Request{
		Op: localapi.OpQuery, CorrelationID: corr, SessionID: id, Kind: string(localapi.QueryGetSession),
	})
	if resp.StatusCode != http.StatusOK || resp.Error != nil {
		t.Fatalf("session status %d err %+v", resp.StatusCode, resp.Error)
	}
	return mustData[sessData](t, resp)
}

func waitJobState(t *testing.T, ep worker.Endpoint, token, sessionID, jobID string) string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var state string
	for {
		resp := workerCall(t, ep, token, localapi.Request{
			Op: localapi.OpQuery, CorrelationID: "corr-job-state", SessionID: sessionID,
			Kind: string(localapi.QueryGetJob), Payload: localapi.JobPayload{JobID: jobID},
		})
		if resp.StatusCode != http.StatusOK || resp.Error != nil {
			t.Fatalf("job status %d err %+v", resp.StatusCode, resp.Error)
		}
		state = mustData[jobData](t, resp).State
		if state != string(engine.JobQueued) && state != string(engine.JobRunning) && state != string(engine.JobValidating) {
			return state
		}
		if time.Now().After(deadline) {
			return state
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func fetchWorker(t *testing.T, port int, token, method, path string, body []byte) (int, []byte) {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, "http://127.0.0.1:"+strconv.Itoa(port)+path, rdr)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	client := &http.Client{
		Timeout: 5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
		Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true},
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	out, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, out
}

func stopWorker(t *testing.T, dir string, pid int) {
	t.Helper()
	proc, err := os.FindProcess(pid)
	if err != nil {
		t.Fatal(err)
	}
	if err := proc.Kill(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		_, err := worker.Discover(ctx, dir)
		cancel()
		held, lockErr := worker.LockHeld(dir)
		if err != nil && lockErr == nil && !held {
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("worker %d still ready\n%s", pid, workerLog(dir))
}
