package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jedrz/changegraph/internal/adapters/sqlite"
	"github.com/jedrz/changegraph/internal/analysis"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/walk"
)

type countClient struct {
	calls  int
	bodies []string
}

func (c *countClient) Analyze(context.Context, analysis.Request) (analysis.Response, error) {
	c.calls++
	if len(c.bodies) == 0 {
		return analysis.Response{}, errNoBody
	}
	body := c.bodies[0]
	c.bodies = c.bodies[1:]
	return analysis.Response{FinishReason: "stop", Content: body}, nil
}

var errNoBody = errString("no scripted body")

type errString string

func (e errString) Error() string { return string(e) }

func TestAuthorReviewPacketGate(t *testing.T) {
	ctx := context.Background()
	t.Run("configured_calls_once", func(t *testing.T) {
		store := openBudget(t)
		defer store.Close()
		client := &countClient{bodies: []string{
			`{"schemaVersion":"1.0","files":[{"id":"f1","summary":"touched","status":"hypothesis"}]}`,
		}}
		gate := packetGate{inner: client, ledger: store, model: "model-a", limit: 400, tokens: 200}
		_, status, err := walk.Annotate(ctx, gate, "model-a", oneGraph(), oneFiles(), map[string]string{"A.java": "f1"}, 200)
		if err != nil || status != "ok" || client.calls != 1 {
			t.Fatalf("status %s calls %d err %v", status, client.calls, err)
		}
		state := budgetState(t, store)
		if state.Limit != 400 || state.Reserved != 100 || state.Spent != 0 {
			t.Fatalf("state %+v", state)
		}
	})

	t.Run("missing_key_unconfigured", func(t *testing.T) {
		store := openBudget(t)
		defer store.Close()
		gate := packetGate{inner: offlineModel{}, ledger: store, model: "model-a", limit: 1000, tokens: 200}
		_, status, err := walk.Annotate(ctx, gate, "model-a", oneGraph(), oneFiles(), map[string]string{"A.java": "f1"}, 200)
		if err != nil || !strings.HasPrefix(status, "unconfigured") {
			t.Fatalf("status %s err %v", status, err)
		}
		state := budgetState(t, store)
		if state.Limit != 1000 || state.Reserved != 0 || state.Spent != 0 {
			t.Fatalf("state %+v", state)
		}
	})
}

func TestAuthorReviewBudgetFitsRepair(t *testing.T) {
	ctx := context.Background()
	store := openBudget(t)
	defer store.Close()
	tiny := walk.Indexed{Path: "Tiny.java", After: &walk.SideText{Hash: "t", Text: "class T {}"}}
	wide := walk.Indexed{Path: "Wide.java", After: &walk.SideText{Hash: "w", Text: strings.Repeat("x", 12000)}}
	files := []walk.Indexed{tiny, wide}
	snap := review.SnapshotRef{RepoID: "repo", BaseSHA: "aaa", HeadSHA: "bbb"}
	client := &countClient{bodies: []string{
		"not-json",
		`{"schemaVersion":"1.0","files":[{"id":"f1","summary":"tiny","status":"hypothesis"}]}`,
		`{"schemaVersion":"1.0","files":[{"id":"f2","summary":"wide","status":"hypothesis"}]}`,
	}}
	gate := packetGate{inner: client, ledger: store, model: "model-a", limit: 400, tokens: 200}
	_, status, err := walk.Annotate(ctx, gate, "model-a", walk.BaseGraph(snap, files), files, map[string]string{
		"Tiny.java": "f1",
		"Wide.java": "f2",
	}, 200)
	if err != nil || status != "ok" || client.calls != 3 {
		t.Fatalf("status %s calls %d err %v", status, client.calls, err)
	}
	state := budgetState(t, store)
	if state.Limit != 400 || state.Reserved != 300 || state.Spent != 0 {
		t.Fatalf("state %+v", state)
	}
}

func oneFiles() []walk.Indexed {
	return []walk.Indexed{{Path: "A.java", After: &walk.SideText{Hash: "h", Text: "class A {}"}}}
}

func oneGraph() review.Graph {
	snap := review.SnapshotRef{RepoID: "repo", BaseSHA: "aaa", HeadSHA: "bbb"}
	return walk.BaseGraph(snap, oneFiles())
}

func openBudget(t *testing.T) *sqlite.Store {
	t.Helper()
	store, err := sqlite.Open(context.Background(), filepath.Join(t.TempDir(), "budget.db"))
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func budgetState(t *testing.T, store *sqlite.Store) analysis.BudgetState {
	t.Helper()
	state, err := store.Get(context.Background(), analysis.BudgetID("annotation"))
	if err != nil {
		t.Fatal(err)
	}
	return state
}
