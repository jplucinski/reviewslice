package tui_test

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/tui"
)

func TestHelp(t *testing.T) {
	if err := tui.ValidateBindings(tui.Registry()); err != nil {
		t.Fatal(err)
	}
	seen := map[tui.ActionID]bool{}
	for _, spec := range tui.Registry() {
		if spec.Action == "" || spec.Scope == "" || spec.Help == "" || spec.Binding.Help().Key == "" || len(spec.Binding.Keys()) == 0 {
			t.Fatalf("incomplete binding %+v", spec.Action)
		}
		seen[spec.Action] = true
	}
	for _, id := range tui.KnownActions() {
		if !seen[id] {
			t.Fatalf("registry missing %s", id)
		}
	}

	listLeft, _ := tui.ResolveAction(press(tea.KeyLeft), tui.ScopeList, tui.ActionAvailability{})
	viewLeft, _ := tui.ResolveAction(press(tea.KeyLeft), tui.ScopeViewport, tui.ActionAvailability{})
	if listLeft != tui.ActionNavigationParent || viewLeft != tui.ActionViewportLeft {
		t.Fatalf("left list %s viewport %s", listLeft, viewLeft)
	}

	bar := tui.CommandBar()
	if len(bar) != 4 {
		t.Fatalf("bar %d", len(bar))
	}
	pressed, ok := tui.BarPress(0)
	colon, colonOK := tui.ResolveAction(letter(":"), tui.ScopeList, tui.ActionAvailability{})
	if !ok || pressed != tui.ActionPaletteOpen || !colonOK || colon != pressed {
		t.Fatalf("palette button %s key %s", pressed, colon)
	}
	barText := tui.CommandBarText(true)
	for _, label := range []string{"Polecenia", "Pomoc", "Szukaj", "Wyjdź"} {
		if !strings.Contains(barText, label) {
			t.Fatalf("bar missing %s\n%s", label, barText)
		}
	}
	if strings.Contains(barText, "\x1b[") {
		t.Fatalf("no-color bar has color:\n%s", barText)
	}

	stroke, label, found := tui.HistoryFallback(tui.ScopeList)
	if !found || stroke != "[" || strings.Contains(stroke, "alt") || label == "" {
		t.Fatalf("fallback %q %q %v", stroke, label, found)
	}
	helpText := tui.HelpText(tui.ScopeList, tui.ActionAvailability{}, true)
	if !strings.Contains(helpText, "[") || !strings.Contains(helpText, "Historia wstecz") {
		t.Fatalf("help map:\n%s", helpText)
	}
	if strings.Contains(helpText, "\x1b[") {
		t.Fatalf("no-color help has color:\n%s", helpText)
	}
	disabled := tui.ActionAvailability{Disabled: map[tui.ActionID]string{tui.ActionReviewOpen: "no target"}}
	withReason := tui.HelpText(tui.ScopeList, disabled, true)
	if !strings.Contains(withReason, "r") || !strings.Contains(withReason, "Decyzja") || !strings.Contains(withReason, "no target") {
		t.Fatalf("disabled help:\n%s", withReason)
	}

	helpR, helpOK := tui.DispatchAction(letter("r"), tui.KeyContext{Modal: tui.ScopeHelp, Panel: tui.ScopeList}, tui.ActionAvailability{})
	if !helpOK || helpR != "" {
		t.Fatalf("help consumed r as %s %v", helpR, helpOK)
	}
	question, questionOK := tui.DispatchAction(letter("?"), tui.KeyContext{Panel: tui.ScopeList}, tui.ActionAvailability{})
	if !questionOK || question != tui.ActionHelpOpen {
		t.Fatalf("question %s %v", question, questionOK)
	}

	screen := tui.New(engine.SessionID("s"), idleClient{}).WithInputScope(tui.ScopeList)
	opened, cmd := screen.Update(letter("?"))
	if cmd != nil {
		t.Fatal("help issued a command")
	}
	body := opened.(tui.Model).View().Content
	if !strings.Contains(body, "Polecenia") || !strings.Contains(body, "Historia wstecz") {
		t.Fatalf("open help:\n%s", body)
	}
	again, cmd := opened.Update(letter("r"))
	if cmd != nil {
		t.Fatal("letter under help issued a command")
	}
	if strings.Contains(again.(tui.Model).View().Content, "palette.open") {
		t.Fatal("help letter fell through")
	}
}
