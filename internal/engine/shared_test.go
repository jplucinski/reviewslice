package engine_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
)

func TestSharedSession(t *testing.T) {
	ctx := context.Background()
	snap := review.SnapshotRef{RepoID: "repo", BaseSHA: "base", HeadSHA: "head"}
	human := engine.Actor{Kind: review.AuthorHuman, ID: "alice"}
	agent := engine.Actor{Kind: review.AuthorAgent, ID: "agent-1"}

	t.Run("tui_decision_visible_to_agent", func(t *testing.T) {
		shared := openShared(t)
		sess := createShared(t, shared, "create-visible", snap)
		_, err := shared.RecordDecision(ctx, engine.DecisionCommand{
			CommandID: "dec-waiver", SessionID: sess.ID, NodeID: "chg-1",
			Status: engine.DecisionWaived, ExpectedVersion: 1, Snapshot: snap,
		}, human)
		if !errors.Is(err, engine.ErrRationaleRequired) {
			t.Fatalf("waiver err = %v", err)
		}
		if _, err := shared.RecordDecision(ctx, engine.DecisionCommand{
			CommandID: "dec-human", SessionID: sess.ID, NodeID: "chg-1",
			Status: engine.DecisionHumanReview, ExpectedVersion: 1, Snapshot: snap,
			ObligationIDs: []review.RequirementID{"req-behavior"},
		}, human); err != nil {
			t.Fatal(err)
		}
		if _, err := shared.RecordDecision(ctx, engine.DecisionCommand{
			CommandID: "dec-risk", SessionID: sess.ID, NodeID: "chg-2",
			Status: engine.DecisionAcceptedRisk, Reason: "kept visible",
			ExpectedVersion: 2, Snapshot: snap,
		}, human); err != nil {
			t.Fatal(err)
		}
		humanView, err := shared.View(ctx, sess.ID)
		if err != nil {
			t.Fatal(err)
		}
		agentView, err := shared.View(ctx, sess.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(agentView.Session.Decisions) != 2 || agentView.Session.Decisions[0].Actor.Kind != review.AuthorHuman || agentView.Session.Decisions[0].Status != engine.DecisionHumanReview {
			t.Fatalf("agent decisions %+v", agentView.Session.Decisions)
		}
		if agentView.Session.Decisions[1].Status != engine.DecisionAcceptedRisk || agentView.Session.Decisions[1].Reason != "kept visible" {
			t.Fatalf("accepted risk %+v", agentView.Session.Decisions[1])
		}
		if !reflect.DeepEqual(humanView.Session.Decisions, agentView.Session.Decisions) {
			t.Fatalf("channels differ %+v %+v", humanView.Session.Decisions, agentView.Session.Decisions)
		}
		again, err := shared.RecordDecision(ctx, engine.DecisionCommand{
			CommandID: "dec-human", SessionID: sess.ID, NodeID: "chg-1",
			Status: engine.DecisionHumanReview, ExpectedVersion: 1, Snapshot: snap,
			ObligationIDs: []review.RequirementID{"req-behavior"},
		}, human)
		if err != nil || again.Version != 2 {
			t.Fatalf("replay %+v %v", again, err)
		}
		replayed, err := shared.View(ctx, sess.ID)
		if err != nil || len(replayed.Session.Decisions) != 2 {
			t.Fatalf("replay stored %+v %v", replayed.Session.Decisions, err)
		}
	})

	t.Run("outdated_write_rejected", func(t *testing.T) {
		shared := openShared(t)
		sess := createShared(t, shared, "create-stale", snap)
		var wg sync.WaitGroup
		start := make(chan struct{})
		errs := make([]error, 2)
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				<-start
				_, errs[i] = shared.RecordDecision(ctx, engine.DecisionCommand{
					CommandID: fmt.Sprintf("dec-%d", i), SessionID: sess.ID, NodeID: "chg-1",
					Status: engine.DecisionHumanReview, ExpectedVersion: 1, Snapshot: snap,
				}, human)
			}(i)
		}
		close(start)
		wg.Wait()
		var ok, stale int
		for _, err := range errs {
			switch {
			case err == nil:
				ok++
			case errors.Is(err, engine.ErrVersionConflict):
				stale++
			default:
				t.Fatalf("parallel err %v", err)
			}
		}
		if ok != 1 || stale != 1 {
			t.Fatalf("ok %d stale %d", ok, stale)
		}
		view, err := shared.View(ctx, sess.ID)
		if err != nil {
			t.Fatal(err)
		}
		if view.Session.Version != 2 || len(view.Session.Decisions) != 1 || view.Session.Decisions[0].Status != engine.DecisionHumanReview {
			t.Fatalf("after conflict %+v", view.Session)
		}
		_, err = shared.ProposeDecision(ctx, engine.DecisionCommand{
			CommandID: "dec-agent", SessionID: sess.ID, NodeID: "chg-1",
			Status: engine.DecisionHumanReview, ExpectedVersion: 1, Snapshot: snap,
		}, agent)
		if !errors.Is(err, engine.ErrVersionConflict) {
			t.Fatalf("agent stale %v", err)
		}
		view, err = shared.View(ctx, sess.ID)
		if err != nil || len(view.Session.Decisions) != 1 {
			t.Fatalf("overwritten %+v %v", view.Session.Decisions, err)
		}
	})

	t.Run("one_writer", func(t *testing.T) {
		shared := openShared(t)
		sess := createShared(t, shared, "create-writer", snap)
		if err := shared.ClaimWriter(ctx, human.ID); err != nil {
			t.Fatal(err)
		}
		if err := shared.ClaimWriter(ctx, agent.ID); !errors.Is(err, engine.ErrWriterHeld) {
			t.Fatalf("second writer %v", err)
		}
		view, err := shared.View(ctx, sess.ID)
		if err != nil || view.Session.Version != 1 {
			t.Fatalf("read while held %+v %v", view.Session.Version, err)
		}
		if _, err := shared.RecordDecision(ctx, engine.DecisionCommand{
			CommandID: "dec-agent", SessionID: sess.ID, NodeID: "chg-1",
			Status: engine.DecisionProposed, ExpectedVersion: 1, Snapshot: snap,
		}, agent); !errors.Is(err, engine.ErrWriterHeld) {
			t.Fatalf("agent write %v", err)
		}
		if _, err := shared.RecordDecision(ctx, engine.DecisionCommand{
			CommandID: "dec-human", SessionID: sess.ID, NodeID: "chg-1",
			Status: engine.DecisionHumanReview, ExpectedVersion: 1, Snapshot: snap,
		}, human); err != nil {
			t.Fatal(err)
		}
		if err := shared.ReleaseWriter(ctx, agent.ID); !errors.Is(err, engine.ErrWriterHeld) {
			t.Fatalf("foreign release %v", err)
		}
		if err := shared.ReleaseWriter(ctx, human.ID); err != nil {
			t.Fatal(err)
		}
		if err := shared.ClaimWriter(ctx, agent.ID); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("restart_keeps_subscribers", func(t *testing.T) {
		shared := openShared(t)
		sess := createShared(t, shared, "create-restart", snap)
		if _, err := shared.RecordDecision(ctx, engine.DecisionCommand{
			CommandID: "dec-human", SessionID: sess.ID, NodeID: "chg-1",
			Status: engine.DecisionHumanReview, ExpectedVersion: 1, Snapshot: snap,
		}, human); err != nil {
			t.Fatal(err)
		}
		if err := shared.Note(ctx, engine.ChannelTUI, 2); err != nil {
			t.Fatal(err)
		}
		if err := shared.Note(ctx, engine.ChannelAgent, 2); err != nil {
			t.Fatal(err)
		}
		if err := shared.ClaimWriter(ctx, human.ID); err != nil {
			t.Fatal(err)
		}
		restarted, err := shared.Restart(ctx)
		if err != nil {
			t.Fatal(err)
		}
		subs, err := restarted.Subscribers(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(subs) != 2 || subs[0].Channel != engine.ChannelTUI || subs[0].LastVersion != 2 || subs[1].Channel != engine.ChannelAgent || subs[1].LastVersion != 2 {
			t.Fatalf("subscribers %+v", subs)
		}
		view, err := restarted.View(ctx, sess.ID)
		if err != nil || len(view.Session.Decisions) != 1 || view.Session.Decisions[0].NodeID != "chg-1" {
			t.Fatalf("restart view %+v %v", view.Session.Decisions, err)
		}
		if err := restarted.ClaimWriter(ctx, agent.ID); err != nil {
			t.Fatalf("writer survived restart %v", err)
		}
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := restarted.View(canceled, sess.ID); !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel %v", err)
		}
	})

	t.Run("coverage_from_engine", func(t *testing.T) {
		store := engine.NewMemoryStore()
		shared, err := engine.OpenShared(store)
		if err != nil {
			t.Fatal(err)
		}
		sess, err := shared.CreateSession(ctx, engine.CreateSessionCommand{CommandID: "create-coverage", Snapshot: snap})
		if err != nil {
			t.Fatal(err)
		}
		first, err := shared.View(ctx, sess.ID)
		if err != nil {
			t.Fatal(err)
		}
		second, err := shared.View(ctx, sess.ID)
		if err != nil {
			t.Fatal(err)
		}
		if first.Coverage.StrictCoverageLabel != "N/A" || !reflect.DeepEqual(first.Coverage, second.Coverage) {
			t.Fatalf("coverage %+v %+v", first.Coverage, second.Coverage)
		}
		report, err := engine.NewSessionService(store, nil).GetCoverage(ctx, sess.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(first.Coverage, report) {
			t.Fatalf("view %+v engine %+v", first.Coverage, report)
		}
	})

	t.Run("token_file_private_to_user", func(t *testing.T) {
		dir := t.TempDir()
		humanPath := filepath.Join(dir, "human.token")
		agentPath := filepath.Join(dir, "agent.token")
		humanToken := "human-credential-secret"
		agentToken := "agent-credential-secret"
		if err := engine.WriteCredentialFile(ctx, humanPath, humanToken); err != nil {
			t.Fatal(err)
		}
		if err := engine.WriteCredentialFile(ctx, agentPath, agentToken); err != nil {
			t.Fatal(err)
		}
		humanBody, err := os.ReadFile(humanPath)
		if err != nil {
			t.Fatal(err)
		}
		agentBody, err := os.ReadFile(agentPath)
		if err != nil {
			t.Fatal(err)
		}
		if string(humanBody) != humanToken || string(agentBody) != agentToken || humanToken == agentToken {
			t.Fatal("owner read failed or credentials match")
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

func openShared(t *testing.T) *engine.SharedSession {
	t.Helper()
	shared, err := engine.OpenShared(engine.NewMemoryStore())
	if err != nil {
		t.Fatal(err)
	}
	return shared
}

func createShared(t *testing.T, shared *engine.SharedSession, commandID string, snap review.SnapshotRef) engine.Session {
	t.Helper()
	sess, err := shared.CreateSession(context.Background(), engine.CreateSessionCommand{
		CommandID: commandID,
		Snapshot:  snap,
	})
	if err != nil {
		t.Fatal(err)
	}
	return sess
}
