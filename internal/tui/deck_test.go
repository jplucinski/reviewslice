package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/walk"
)

func TestDeckScreen(t *testing.T) {
	snap := review.SnapshotRef{RepoID: "repo", BaseSHA: "aaa", HeadSHA: "bbb"}
	g := walk.BaseGraph(snap, []walk.Indexed{{
		Path: "A.java",
		Before: &walk.SideText{Hash: "0"},
		After:  &walk.SideText{Hash: "1"},
	}})
	g.Nodes[0].Summary = "adds A"
	g.Nodes[1].Summary = "type A"
	blobs := map[string]walk.Blob{"f1": {Before: "class A {}", After: "class A { int x; }"}}
	m := NewDeck(DeckInput{
		SessionID: "sess", Graph: g, Blobs: blobs,
		Form: FormInput{Ctx: context.Background(), SessionID: "sess", ActorID: "human", Target: "ch", Snapshot: snap, Version: 2, Commands: deckCommands{}},
	})
	m = deckSize(t, m, 40, 16)
	body := deckText(m)
	if !strings.Contains(body, "adds A") {
		t.Fatalf("start %s", body)
	}
	m = deckKey(t, m, tea.KeyDown)
	diffBody := deckText(m)
	if !strings.Contains(diffBody, "A.java") {
		t.Fatalf("hunk %s", diffBody)
	}
	if !strings.Contains(diffBody, "+") && !strings.Contains(diffBody, "-") {
		t.Fatalf("expected diff markers on hunk: %s", diffBody)
	}
	m = deckKey(t, m, 'v')
	afterV := deckText(m)
	if afterV == diffBody {
		t.Fatalf("v did not change view: %s", afterV)
	}
	if strings.Contains(afterV, "int x") || strings.Contains(afterV, "+") {
		t.Fatalf("v should show BASE, got: %s", afterV)
	}
	if !strings.Contains(afterV, "class A {}") {
		t.Fatalf("v should show BASE text: %s", afterV)
	}
	m = deckKey(t, m, 'v')
	afterV2 := deckText(m)
	if !strings.Contains(afterV2, "class A { int x; }") {
		t.Fatalf("v should show HEAD text: %s", afterV2)
	}
	for _, line := range strings.Split(afterV2, "\n") {
		if strings.HasPrefix(line, "+") {
			t.Fatalf("HEAD should not have + lines: %q in %s", line, afterV2)
		}
	}
	m = NewDeck(DeckInput{SessionID: "sess", Graph: g, Blobs: blobs, Form: FormInput{Ctx: context.Background(), SessionID: "sess", ActorID: "human", Target: "ch", Snapshot: snap, Version: 2, Commands: deckCommands{}}})
	m = deckSize(t, m, 40, 16)
	m = deckKey(t, m, tea.KeyDown)
	scrolled := deckText(m)
	m = deckKey(t, m, tea.KeyDown)
	if deckText(m) == scrolled && strings.Contains(scrolled, "class A") {
		t.Fatal("down scrolled the diff")
	}
	m = NewDeck(DeckInput{SessionID: "sess", Graph: g, Blobs: blobs, Form: FormInput{Ctx: context.Background(), SessionID: "sess", ActorID: "human", Target: "ch", Snapshot: snap, Version: 2, Commands: deckCommands{}}})
	m = deckSize(t, m, 40, 16)
	before := deckText(m)
	m = deckKey(t, m, 'v')
	if deckText(m) != before {
		t.Fatal("v changed the summary")
	}
	m = deckKey(t, m, 'r')
	if !strings.Contains(deckText(m), "Uzasadnienie") {
		t.Fatalf("decision %s", deckText(m))
	}
	if g.Nodes[0].Summary != "adds A" {
		t.Fatal("r changed the summary")
	}
}

type deckCommands struct{}

func (deckCommands) RecordDecision(ctx context.Context, cmd engine.DecisionCommand, actor engine.Actor) (engine.CommandResult, error) {
	return engine.CommandResult{}, nil
}
func (deckCommands) RecordFeedback(ctx context.Context, cmd engine.FeedbackCommand, actor engine.Actor) (engine.CommandResult, error) {
	return engine.CommandResult{}, nil
}
func (deckCommands) RequestAnalysis(ctx context.Context, cmd engine.RequestAnalysisCommand) (engine.JobRef, error) {
	return engine.JobRef{}, nil
}
func (deckCommands) LoadSession(ctx context.Context, id engine.SessionID) (engine.SessionAggregate, error) {
	return engine.SessionAggregate{}, nil
}

func deckSize(t *testing.T, m DeckModel, w, h int) DeckModel {
	t.Helper()
	next, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return next.(DeckModel)
}

func deckKey(t *testing.T, m DeckModel, code rune) DeckModel {
	t.Helper()
	next, _ := m.Update(tea.KeyPressMsg{Code: code, Text: string(code)})
	return next.(DeckModel)
}

func deckText(m DeckModel) string { return m.View().Content }