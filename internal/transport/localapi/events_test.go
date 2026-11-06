package localapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/jedrz/changegraph/internal/agent"
	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/presentation"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/transport/localapi"
	"github.com/jedrz/changegraph/internal/tui"
)

func TestT49Stage1(t *testing.T) {
	t.Run("reconnect_from_last_version", func(t *testing.T) {
		ctx := context.Background()
		log := newEventLog(t, 8)
		publishSession(t, log, 1, 2)
		first, err := log.Read(ctx, 0)
		if err != nil {
			t.Fatal(err)
		}
		if first.ResyncRequired || first.SessionVersion != 2 || len(first.Events) != 2 || first.Events[0].Version != 1 || first.Events[1].Version != 2 {
			t.Fatalf("first %+v", first)
		}
		publishSession(t, log, 3, 3)
		next, err := log.Read(ctx, 2)
		if err != nil {
			t.Fatal(err)
		}
		if next.ResyncRequired || len(next.Events) != 1 || next.Events[0].Version != 3 || next.Events[0].Kind != "decision" || next.SessionVersion != 3 {
			t.Fatalf("reconnect %+v", next)
		}
		caught, err := log.Read(ctx, 3)
		if err != nil || caught.ResyncRequired || len(caught.Events) != 0 || caught.SessionVersion != 3 {
			t.Fatalf("caught up %+v %v", caught, err)
		}
	})

	t.Run("bounded_gap_resync", func(t *testing.T) {
		ctx := context.Background()
		log := newEventLog(t, 2)
		publishSession(t, log, 1, 3)
		batch, err := log.Read(ctx, 0)
		if err != nil {
			t.Fatal(err)
		}
		if !batch.ResyncRequired || batch.SessionVersion != 3 || len(batch.Events) != 1 || batch.Events[0].Kind != localapi.EventResyncRequired || batch.Events[0].Version != 0 || batch.Events[0].SessionVersion != 3 {
			t.Fatalf("gap %+v", batch)
		}
		kept, err := log.Read(ctx, 1)
		if err != nil || kept.ResyncRequired || len(kept.Events) != 2 || kept.Events[0].Version != 2 || kept.Events[1].Version != 3 {
			t.Fatalf("retained %+v %v", kept, err)
		}
		if _, err := log.Publish(ctx, localapi.Event{SessionID: "sess-1", SessionVersion: 3, Kind: "decision"}); err == nil {
			t.Fatal("outdated publish stored")
		}
	})

	t.Run("writer_is_not_blocked", func(t *testing.T) {
		log := newEventLog(t, 2)
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		done := make(chan struct{})
		go func() {
			defer close(done)
			for ctx.Err() == nil {
				_, _ = log.Read(ctx, 0)
			}
		}()
		for i := int64(1); i <= 40; i++ {
			if _, err := log.Publish(ctx, localapi.Event{SessionID: "sess-1", SessionVersion: i, Kind: "decision"}); err != nil {
				t.Fatal(err)
			}
		}
		cancel()
		<-done
		batch, err := log.Read(context.Background(), 0)
		if err != nil {
			t.Fatal(err)
		}
		if !batch.ResyncRequired || batch.SessionVersion != 40 || batch.Events[0].Kind != localapi.EventResyncRequired {
			t.Fatalf("backpressure %+v", batch)
		}
	})

	t.Run("restart_resumes_at_session_version", func(t *testing.T) {
		ctx := context.Background()
		fresh := newEventLog(t, 4)
		if err := fresh.Restore(ctx, 7); err != nil {
			t.Fatal(err)
		}
		same, err := fresh.Read(ctx, 7)
		if err != nil || same.ResyncRequired || len(same.Events) != 0 || same.SessionVersion != 7 {
			t.Fatalf("resume %+v %v", same, err)
		}
		behind, err := fresh.Read(ctx, 6)
		if err != nil || !behind.ResyncRequired || behind.SessionVersion != 7 || behind.Events[0].Kind != localapi.EventResyncRequired {
			t.Fatalf("stale cursor %+v %v", behind, err)
		}
		if _, err := fresh.Publish(ctx, localapi.Event{SessionID: "sess-1", SessionVersion: 8, Kind: "decision"}); err != nil {
			t.Fatal(err)
		}
		again, err := fresh.Read(ctx, 7)
		if err != nil || again.ResyncRequired || len(again.Events) != 1 || again.Events[0].Version != 8 {
			t.Fatalf("after restart %+v %v", again, err)
		}
	})

	t.Run("http_client", func(t *testing.T) {
		ctx := context.Background()
		log := newEventLog(t, 2)
		publishSession(t, log, 1, 3)
		handler := localapi.NewEventsHandler(&fakeServices{}, testCreds(), log)
		denied := do(t, handler, http.MethodGet, "/v1/events?lastVersion=0", "", nil, nil, nil)
		deniedBody := decode(t, denied)
		if denied.Code != http.StatusUnauthorized || deniedBody.Error == nil || deniedBody.Error.Code != localapi.CodeUnauthorized {
			t.Fatalf("auth %d %+v", denied.Code, deniedBody.Error)
		}
		origin := do(t, handler, http.MethodGet, "/v1/events?lastVersion=0", humanToken, nil, nil, func(r *http.Request) {
			r.Header.Set("Origin", "https://example.test")
		})
		originBody := decode(t, origin)
		if origin.Code != http.StatusForbidden || originBody.Error == nil || originBody.Error.Code != localapi.CodeBrowserOrigin {
			t.Fatalf("origin %d %+v", origin.Code, originBody.Error)
		}
		bad := do(t, handler, http.MethodGet, "/v1/events?lastVersion=-1", humanToken, nil, nil, nil)
		badBody := decode(t, bad)
		if bad.Code != http.StatusBadRequest || badBody.Error == nil || badBody.Error.Code != localapi.CodeInvalidInput {
			t.Fatalf("cursor %d %+v", bad.Code, badBody.Error)
		}
		agent := do(t, handler, http.MethodGet, "/v1/events?lastVersion=1", agentToken, nil, nil, nil)
		var kept localapi.EventBatch
		if err := json.Unmarshal(agent.Body.Bytes(), &kept); err != nil {
			t.Fatal(err)
		}
		if agent.Code != http.StatusOK || kept.ResyncRequired || len(kept.Events) != 2 || kept.Events[0].Version != 2 || kept.SessionVersion != 3 {
			t.Fatalf("agent %+v %s", kept, agent.Body.String())
		}

		srv := httptest.NewServer(handler)
		t.Cleanup(srv.Close)
		client := localapi.NewClient(localapi.Endpoint{
			Port: mustPort(t, srv.URL), Protocol: localapi.ProtocolMajor, InstanceID: instanceID, Token: humanToken,
		}, nil)
		gap, err := client.Events(ctx, 0)
		if err != nil {
			t.Fatal(err)
		}
		if gap.Protocol != localapi.ProtocolMajor || gap.SchemaVersion != localapi.SchemaVersion || !gap.ResyncRequired || gap.SessionVersion != 3 || gap.Events[0].Kind != localapi.EventResyncRequired {
			t.Fatalf("client gap %+v", gap)
		}
		live, err := client.Events(ctx, 2)
		if err != nil || live.ResyncRequired || len(live.Events) != 1 || live.Events[0].Version != 3 {
			t.Fatalf("client live %+v %v", live, err)
		}
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := client.Events(canceled, 2); !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel %v", err)
		}
	})
}

func TestEvents(t *testing.T) {
	t.Run("disconnect_reconnect", func(t *testing.T) {
		ctx := context.Background()
		log := newEventLog(t, 8)
		publishSession(t, log, 1, 2)
		first, err := log.Read(ctx, 0)
		if err != nil {
			t.Fatal(err)
		}
		if first.ResyncRequired || len(first.Events) != 2 || first.Events[1].Version != 2 {
			t.Fatalf("first %+v", first)
		}
		publishSession(t, log, 3, 3)
		next, err := log.Read(ctx, 2)
		if err != nil || next.ResyncRequired || len(next.Events) != 1 || next.Events[0].Version != 3 {
			t.Fatalf("reconnect %+v %v", next, err)
		}
	})

	t.Run("backpressure_does_not_block_writer", func(t *testing.T) {
		log := newEventLog(t, 2)
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		done := make(chan struct{})
		go func() {
			defer close(done)
			for ctx.Err() == nil {
				_, _ = log.Read(ctx, 0)
			}
		}()
		for i := int64(1); i <= 40; i++ {
			if _, err := log.Publish(ctx, localapi.Event{SessionID: "sess-1", SessionVersion: i, Kind: "decision"}); err != nil {
				t.Fatal(err)
			}
		}
		cancel()
		<-done
		batch, err := log.Read(context.Background(), 0)
		if err != nil || !batch.ResyncRequired || batch.SessionVersion != 40 {
			t.Fatalf("backpressure %+v %v", batch, err)
		}
	})
}

func TestT49Stage2(t *testing.T) {
	ctx := context.Background()
	snap := stageSnapshot()

	t.Run("shared_decision_and_coverage", func(t *testing.T) {
		h, _ := newSharedHandler(t)
		opened := openSharedSession(t, h, "create-shared")
		record := localapi.DecisionPayload{NodeID: "n1", Status: engine.DecisionHumanReview, Snapshot: snap, ObligationIDs: []review.RequirementID{"req-behavior"}}
		first := postCall(t, h, stageCall{
			kind: localapi.CommandRecordDecision, id: "dec-human", version: version(1), session: opened, corr: "corr-human", payload: record,
		})
		assertOK(t, first)
		risk := postCall(t, h, stageCall{
			kind: localapi.CommandRecordDecision, id: "dec-risk", version: version(2), session: opened, corr: "corr-risk",
			payload: localapi.DecisionPayload{NodeID: "n2", Status: engine.DecisionAcceptedRisk, Reason: "kept visible", Snapshot: snap},
		})
		assertOK(t, risk)
		srv := httptest.NewServer(h)
		t.Cleanup(srv.Close)
		port := mustPort(t, srv.URL)
		humanClient := localapi.NewClient(localapi.Endpoint{Port: port, Protocol: localapi.ProtocolMajor, InstanceID: instanceID, Token: humanToken}, nil)
		agentClient := localapi.NewClient(localapi.Endpoint{Port: port, Protocol: localapi.ProtocolMajor, InstanceID: instanceID, Token: agentToken}, nil)
		tuiView, err := tui.ReadDecisions(ctx, humanClient, 0)
		if err != nil {
			t.Fatal(err)
		}
		agentView, err := agent.ReadDecisions(ctx, agentClient, 0)
		if err != nil {
			t.Fatal(err)
		}
		if tuiView.ResyncRequired || agentView.ResyncRequired || len(tuiView.Decisions) != 2 || len(agentView.Decisions) != 2 {
			t.Fatalf("tui %+v agent %+v", tuiView, agentView)
		}
		for _, view := range []struct {
			name string
			got  tui.SharedDecision
		}{
			{"tui", tuiView.Decisions[0]},
		} {
			if view.got.AuthorKind != string(review.AuthorHuman) || view.got.ActorID != localapi.HumanActorID || view.got.NodeID != "n1" || view.got.Status != engine.DecisionHumanReview {
				t.Fatalf("%s decision %+v", view.name, view.got)
			}
		}
		if agentView.Decisions[0].AuthorKind != string(review.AuthorHuman) || agentView.Decisions[0].ActorID != localapi.HumanActorID || agentView.Decisions[1].Status != engine.DecisionAcceptedRisk || agentView.Decisions[1].Reason != "kept visible" {
			t.Fatalf("agent decisions %+v", agentView.Decisions)
		}
		if tuiView.Decisions[1].Status != engine.DecisionAcceptedRisk || tuiView.Decisions[1].NodeID != agentView.Decisions[1].NodeID {
			t.Fatalf("tui risk %+v", tuiView.Decisions[1])
		}
		humanCov := mustData[covData](t, postQuery(t, h, humanToken, "corr-cov-h", opened, localapi.QueryGetCoverage, nil, 0))
		agentCov := mustData[covData](t, postQuery(t, h, agentToken, "corr-cov-a", opened, localapi.QueryGetCoverage, nil, 0))
		if humanCov.StrictCoverageLabel == "" || humanCov != agentCov {
			t.Fatalf("coverage %+v %+v", humanCov, agentCov)
		}
		sess := loadSession(t, h, opened, "corr-shared-get")
		if len(sess.Decisions) != 2 || sess.Decisions[0].ActorKind != string(review.AuthorHuman) || sess.Decisions[1].Status != engine.DecisionAcceptedRisk {
			t.Fatalf("stored %+v", sess.Decisions)
		}
	})

	t.Run("outdated_write", func(t *testing.T) {
		h, _ := newSharedHandler(t)
		opened := openSharedSession(t, h, "create-stale")
		payload := localapi.DecisionPayload{NodeID: "n1", Status: engine.DecisionHumanReview, Snapshot: snap}
		bodies := [][]byte{
			sharedCommand(t, localapi.CommandRecordDecision, "dec-a", "corr-a", opened, version(1), payload),
			sharedCommand(t, localapi.CommandRecordDecision, "dec-b", "corr-b", opened, version(1), payload),
		}
		var wg sync.WaitGroup
		codes := make([]int, 2)
		for i := range bodies {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				rec := httptest.NewRecorder()
				req := httptest.NewRequest(http.MethodPost, "/v1/commands", bytes.NewReader(bodies[i]))
				req.Host = "127.0.0.1"
				req.RemoteAddr = "127.0.0.1:4242"
				req.Header.Set("Authorization", "Bearer "+humanToken)
				req.Header.Set("Content-Type", "application/json")
				h.ServeHTTP(rec, req)
				codes[i] = rec.Code
			}(i)
		}
		wg.Wait()
		var ok, stale int
		for _, code := range codes {
			switch code {
			case http.StatusOK:
				ok++
			case http.StatusConflict:
				stale++
			default:
				t.Fatalf("code %d", code)
			}
		}
		if ok != 1 || stale != 1 {
			t.Fatalf("ok %d stale %d codes %v", ok, stale, codes)
		}
		sess := loadSession(t, h, opened, "corr-stale-get")
		if sess.Version != 2 || len(sess.Decisions) != 1 {
			t.Fatalf("stored %+v", sess)
		}
	})

	t.Run("one_writer", func(t *testing.T) {
		h, log := newSharedHandler(t)
		opened := openSharedSession(t, h, "create-writer")
		if err := log.ClaimWriter(ctx, localapi.HumanActorID); err != nil {
			t.Fatal(err)
		}
		if err := log.ClaimWriter(ctx, localapi.AgentActorID); !errors.Is(err, localapi.ErrWriterHeld) {
			t.Fatalf("second writer %v", err)
		}
		rejected := postCall(t, h, stageCall{
			kind: localapi.CommandRecordDecision, id: "dec-agent", version: version(1), session: opened, corr: "corr-agent",
			token: agentToken, payload: localapi.DecisionPayload{NodeID: "n1", Status: engine.DecisionProposed, Snapshot: snap},
		})
		if rejected.StatusCode != http.StatusConflict || rejected.Error == nil || rejected.Error.Code != localapi.CodeWriterHeld || !rejected.Error.Retryable {
			t.Fatalf("agent write %+v", rejected.Error)
		}
		kept := postCall(t, h, stageCall{
			kind: localapi.CommandRecordDecision, id: "dec-human", version: version(1), session: opened, corr: "corr-human",
			payload: localapi.DecisionPayload{NodeID: "n1", Status: engine.DecisionHumanReview, Snapshot: snap},
		})
		assertOK(t, kept)
		live := do(t, h, http.MethodGet, "/v1/events?lastVersion=1", agentToken, nil, nil, nil)
		if live.Code != http.StatusOK {
			t.Fatalf("read while held %d %s", live.Code, live.Body.String())
		}
		if err := log.ReleaseWriter(ctx, localapi.HumanActorID); err != nil {
			t.Fatal(err)
		}
		if err := log.ClaimWriter(ctx, localapi.AgentActorID); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("restart_subscribers", func(t *testing.T) {
		h, log := newSharedHandler(t)
		opened := openSharedSession(t, h, "create-restart")
		kept := postCall(t, h, stageCall{
			kind: localapi.CommandRecordDecision, id: "dec-human", version: version(1), session: opened, corr: "corr-human",
			payload: localapi.DecisionPayload{NodeID: "n1", Status: engine.DecisionHumanReview, Snapshot: snap},
		})
		assertOK(t, kept)
		srv := httptest.NewServer(h)
		t.Cleanup(srv.Close)
		port := mustPort(t, srv.URL)
		humanClient := localapi.NewClient(localapi.Endpoint{Port: port, Protocol: localapi.ProtocolMajor, InstanceID: instanceID, Token: humanToken}, nil)
		agentClient := localapi.NewClient(localapi.Endpoint{Port: port, Protocol: localapi.ProtocolMajor, InstanceID: instanceID, Token: agentToken}, nil)
		humanView, err := tui.ReadDecisions(ctx, humanClient, 0)
		if err != nil {
			t.Fatal(err)
		}
		agentView, err := agent.ReadDecisions(ctx, agentClient, 0)
		if err != nil {
			t.Fatal(err)
		}
		if humanView.ResyncRequired || len(humanView.Decisions) != 1 || agentView.SessionVersion != humanView.SessionVersion {
			t.Fatalf("before restart %+v %+v", humanView, agentView)
		}
		saved, err := log.Subscribers(ctx)
		if err != nil {
			t.Fatal(err)
		}
		fresh := newEventLog(t, 16)
		if err := fresh.Restore(ctx, humanView.SessionVersion); err != nil {
			t.Fatal(err)
		}
		if err := fresh.RestoreSubscribers(ctx, saved); err != nil {
			t.Fatal(err)
		}
		again, err := fresh.Subscribers(ctx)
		if err != nil || len(again) != 2 || again[0].Channel != "tui" || again[1].Channel != "agent" || again[0].LastVersion != humanView.SessionVersion || again[1].LastVersion != agentView.SessionVersion {
			t.Fatalf("subscribers %+v %v", again, err)
		}
		caught, err := fresh.Read(ctx, again[0].LastVersion)
		if err != nil || caught.ResyncRequired || len(caught.Events) != 0 || caught.SessionVersion != humanView.SessionVersion {
			t.Fatalf("resume %+v %v", caught, err)
		}
		sess := loadSession(t, h, opened, "corr-restart-get")
		if len(sess.Decisions) != 1 || sess.Decisions[0].ActorKind != string(review.AuthorHuman) || sess.Decisions[0].NodeID != "n1" {
			t.Fatalf("durable %+v", sess.Decisions)
		}
	})

	t.Run("credential_file", func(t *testing.T) {
		dir := t.TempDir()
		humanPath := filepath.Join(dir, "human.token")
		agentPath := filepath.Join(dir, "agent.token")
		if err := engine.WriteCredentialFile(ctx, humanPath, humanToken); err != nil {
			t.Fatal(err)
		}
		if err := engine.WriteCredentialFile(ctx, agentPath, agentToken); err != nil {
			t.Fatal(err)
		}
		humanBody, err := os.ReadFile(humanPath)
		if err != nil || string(humanBody) != humanToken {
			t.Fatalf("human file %q %v", humanBody, err)
		}
		agentBody, err := os.ReadFile(agentPath)
		if err != nil || string(agentBody) != agentToken || humanToken == agentToken {
			t.Fatalf("agent file %q %v", agentBody, err)
		}
		for _, path := range []string{humanPath, agentPath} {
			open, err := engine.CredentialOpenToOthers(ctx, path)
			if err != nil {
				t.Fatal(err)
			}
			if open {
				t.Fatalf("%s is readable by another user", path)
			}
		}
	})
}

func newSharedHandler(t *testing.T) (http.Handler, *localapi.EventLog) {
	t.Helper()
	store := engine.NewMemoryStore()
	src := &stageSource{store: store}
	log := newEventLog(t, 16)
	handler := localapi.NewEventsHandler(
		localapi.NewDispatcher(engine.NewSessionService(store, nil), store, presentation.New(src)),
		testCreds(),
		log,
	)
	return handler, log
}

func openSharedSession(t *testing.T, h http.Handler, commandID string) string {
	t.Helper()
	created := postCall(t, h, stageCall{
		kind: localapi.CommandCreateSession, id: commandID, corr: "corr-" + commandID,
		payload: localapi.CreateSessionPayload{Snapshot: stageSnapshot()},
	})
	assertOK(t, created)
	return mustData[cmdData](t, created).SessionID
}

func sharedCommand(t *testing.T, kind localapi.CommandKind, id, corr, session string, ver *int64, payload any) []byte {
	t.Helper()
	fields := commandFields(kind, payload)
	fields["commandId"] = id
	fields["correlationId"] = corr
	fields["sessionId"] = session
	if ver != nil {
		fields["expectedVersion"] = *ver
	}
	return envelope(t, fields)
}

func newEventLog(t *testing.T, capacity int) *localapi.EventLog {
	t.Helper()
	log, err := localapi.NewEventLog(capacity)
	if err != nil {
		t.Fatal(err)
	}
	return log
}

func publishSession(t *testing.T, log *localapi.EventLog, from, to int64) {
	t.Helper()
	for v := from; v <= to; v++ {
		ev, err := log.Publish(context.Background(), localapi.Event{
			SessionID: "sess-1", SessionVersion: v, Kind: "decision",
		})
		if err != nil {
			t.Fatal(err)
		}
		if ev.Version != v {
			t.Fatalf("version %d", ev.Version)
		}
	}
}
