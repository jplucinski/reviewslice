package tui_test

import (
	"context"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/presentation"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/tui"
)

func TestNavigate(t *testing.T) {
	t.Run("drill", func(t *testing.T) {
		log := &visitLog{}
		nav := newNav(t, log)
		nav = pressKey(t, nav, tea.KeyDown)
		if nav.Selection() != 1 || nav.State().Focus != "a" {
			t.Fatalf("down selection %d focus %s", nav.Selection(), nav.State().Focus)
		}
		if len(nav.State().History) != 0 {
			t.Fatal("selection pushed history")
		}
		nav, cmd := pressKeyCmd(t, nav, tea.KeyRight)
		if cmd == nil {
			t.Fatal("enter produced no visit")
		}
		runVisit(cmd)
		if nav.State().Focus != "d" || len(nav.State().GraphPath) != 2 {
			t.Fatalf("enter focus %s path %v", nav.State().Focus, nav.State().GraphPath)
		}
		nav = pressKey(t, nav, tea.KeyLeft)
		if nav.State().Focus != "a" || nav.Selection() != 1 || nav.State().Scroll != 1 {
			t.Fatalf("back focus %s selection %d scroll %d", nav.State().Focus, nav.Selection(), nav.State().Scroll)
		}
		if len(log.cmds) != 1 || log.cmds[0].Kind != engine.VisitVisited || log.cmds[0].NodeID != "d" {
			t.Fatalf("visits %+v", log.cmds)
		}
		for _, got := range log.cmds {
			if got.Kind == engine.VisitReviewed {
				t.Fatal("navigation recorded a review")
			}
		}
	})

	t.Run("root_boundary", func(t *testing.T) {
		nav := newNav(t, nil)
		nav = pressKey(t, nav, tea.KeyLeft)
		if nav.Notice() != "Poziom główny" || nav.State().Focus != "a" || len(nav.State().History) != 0 {
			t.Fatalf("root %+v notice %s", nav.State().GraphPath, nav.Notice())
		}
		nav = pressKey(t, nav, tea.KeyUp)
		if nav.Selection() != 0 || nav.Notice() != "already at the top" {
			t.Fatalf("top selection %d notice %s", nav.Selection(), nav.Notice())
		}
	})

	t.Run("tab_order", func(t *testing.T) {
		nav := newNav(t, nil)
		nav = pressKey(t, nav, tea.KeyDown)
		before := len(nav.State().History)
		selected := nav.Selection()
		nav = pressKey(t, nav, tea.KeyTab)
		if nav.Panel() != "column" {
			t.Fatalf("tab panel %s", nav.Panel())
		}
		nav = pressKey(t, nav, tea.KeyTab)
		if nav.Panel() != "details" {
			t.Fatalf("tab panel %s", nav.Panel())
		}
		nav = pressKey(t, nav, tea.KeyTab)
		if nav.Panel() != "categories" {
			t.Fatalf("tab wrap %s", nav.Panel())
		}
		nav = shiftTab(t, nav)
		if nav.Panel() != "details" || nav.Selection() != selected || len(nav.State().History) != before {
			t.Fatalf("shift+tab panel %s selection %d history %d", nav.Panel(), nav.Selection(), len(nav.State().History))
		}
	})

	t.Run("home_end_page", func(t *testing.T) {
		nav := newNav(t, nil)
		nav = pressKey(t, nav, tea.KeyEnd)
		if nav.Selection() != 3 {
			t.Fatalf("end %d", nav.Selection())
		}
		nav = pressKey(t, nav, tea.KeyHome)
		if nav.Selection() != 0 {
			t.Fatalf("home %d", nav.Selection())
		}
		nav = pressKey(t, nav, tea.KeyPgDown)
		if nav.Selection() != 2 {
			t.Fatalf("page down %d", nav.Selection())
		}
		nav = pressKey(t, nav, tea.KeyPgUp)
		if nav.Selection() != 0 || len(nav.State().History) != 0 {
			t.Fatalf("page up %d history %d", nav.Selection(), len(nav.State().History))
		}
	})

	t.Run("history", func(t *testing.T) {
		nav := newNav(t, &visitLog{})
		nav, _ = pressKeyCmd(t, nav, tea.KeyEnter)
		if nav.State().Focus != "b" {
			t.Fatalf("enter %s", nav.State().Focus)
		}
		nav = pressText(t, nav, "[")
		if nav.State().Focus != "a" || nav.State().Scroll != 0 {
			t.Fatalf("history back %+v", nav.State())
		}
		nav = pressText(t, nav, "]")
		if nav.State().Focus != "b" || len(nav.State().GraphPath) != 2 {
			t.Fatalf("history forward focus %s path %v", nav.State().Focus, nav.State().GraphPath)
		}
	})

	t.Run("resize", func(t *testing.T) {
		nav := newNav(t, nil)
		nav = pressKey(t, nav, tea.KeyDown)
		next, cmd := nav.Update(tea.WindowSizeMsg{Width: 40, Height: 10})
		if cmd != nil {
			t.Fatal("resize issued a command")
		}
		next, _ = next.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
		if next.State().Focus != "a" || next.Selection() != 1 || next.State().Scroll != 1 {
			t.Fatalf("resize focus %s selection %d scroll %d", next.State().Focus, next.Selection(), next.State().Scroll)
		}
	})

	t.Run("shared_node", func(t *testing.T) {
		nav := newNav(t, nil)
		nav, _ = pressKeyCmd(t, nav, tea.KeyEnter)
		beforeHist := len(nav.State().History)
		beforePath := append([]review.NodeID(nil), nav.State().GraphPath...)
		nav, err := nav.JumpShared("architecture", "b")
		if err != nil {
			t.Fatal(err)
		}
		if nav.State().Lens != "architecture" {
			t.Fatalf("lens %s", nav.State().Lens)
		}
		if len(nav.State().History) != beforeHist {
			t.Fatalf("shared jump history %d want %d", len(nav.State().History), beforeHist)
		}
		if pathString(nav.State().GraphPath) != pathString(beforePath) {
			t.Fatalf("shared jump path %v", nav.State().GraphPath)
		}
	})

	t.Run("cycle", func(t *testing.T) {
		nav := newNav(t, &visitLog{})
		nav, _ = pressKeyCmd(t, nav, tea.KeyEnter)
		nav, _ = pressKeyCmd(t, nav, tea.KeyEnter)
		if nav.State().Focus != "c" {
			t.Fatalf("at %s", nav.State().Focus)
		}
		nav, _ = pressKeyCmd(t, nav, tea.KeyEnter)
		if nav.State().Cycle == nil || nav.State().Cycle.From != "c" || nav.State().Cycle.To != "a" {
			t.Fatalf("cycle %+v", nav.State().Cycle)
		}
		if pathString(nav.State().GraphPath) != "a/b/c" {
			t.Fatalf("cycle grew path %v", nav.State().GraphPath)
		}
	})
}

func newNav(t *testing.T, visits tui.VisitRecorder) tui.Navigator {
	t.Helper()
	state := presentation.NavigationState{
		Lens:      "behavior",
		Graph:     navGraph(),
		GraphPath: []review.NodeID{"a"},
		Focus:     "a",
	}
	return tui.NewNavigator(state, visits, engine.SessionID("sess-nav"))
}

func navGraph() review.Graph {
	return review.Graph{
		SchemaVersion: "1.0",
		GraphID:       "g-nav",
		Nodes: []review.Node{
			{ID: "a", Type: review.NodeTypeBehavior, Title: "A"},
			{ID: "b", Type: review.NodeTypeBehavior, Title: "B"},
			{ID: "c", Type: review.NodeTypeBehavior, Title: "C"},
			{ID: "d", Type: review.NodeTypeBehavior, Title: "D"},
			{ID: "e", Type: review.NodeTypeBehavior, Title: "E"},
			{ID: "f", Type: review.NodeTypeBehavior, Title: "F"},
		},
		Edges: []review.Edge{
			{ID: "ab", FromID: "a", ToID: "b"},
			{ID: "ad", FromID: "a", ToID: "d"},
			{ID: "ae", FromID: "a", ToID: "e"},
			{ID: "af", FromID: "a", ToID: "f"},
			{ID: "bc", FromID: "b", ToID: "c"},
			{ID: "ca", FromID: "c", ToID: "a"},
		},
	}
}

func pressKey(t *testing.T, nav tui.Navigator, code rune) tui.Navigator {
	t.Helper()
	next, cmd := pressKeyCmd(t, nav, code)
	if cmd != nil {
		t.Fatalf("key %q issued a visit", code)
	}
	return next
}

func pressKeyCmd(t *testing.T, nav tui.Navigator, code rune) (tui.Navigator, tea.Cmd) {
	t.Helper()
	return nav.Update(tea.KeyPressMsg{Code: code})
}

func shiftTab(t *testing.T, nav tui.Navigator) tui.Navigator {
	t.Helper()
	next, cmd := nav.Update(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	if cmd != nil {
		t.Fatal("focus change issued a visit")
	}
	return next
}

func pressText(t *testing.T, nav tui.Navigator, text string) tui.Navigator {
	t.Helper()
	next, cmd := nav.Update(tea.KeyPressMsg{Code: rune(text[0]), Text: text})
	if cmd != nil {
		t.Fatal("history key issued a visit")
	}
	return next
}

func runVisit(cmd tea.Cmd) {
	cmd()
}

func pathString(ids []review.NodeID) string {
	out := ""
	for i, id := range ids {
		if i > 0 {
			out += "/"
		}
		out += string(id)
	}
	return out
}

type visitLog struct {
	cmds []engine.VisitCommand
}

func (v *visitLog) RecordVisit(_ context.Context, cmd engine.VisitCommand) error {
	v.cmds = append(v.cmds, cmd)
	return nil
}
