package tui_test

import (
	"strings"
	"testing"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/jedrz/changegraph/internal/tui"
)

func TestKeyRouting(t *testing.T) {
	t.Run("global", func(t *testing.T) {
		if err := tui.ValidateBindings(tui.Registry()); err != nil {
			t.Fatal(err)
		}

		listUp, upOK := tui.ResolveAction(press(tea.KeyUp), tui.ScopeList, tui.ActionAvailability{})
		if listUp != tui.ActionListPrevious || !upOK {
			t.Fatalf("list up = %s consumed %v", listUp, upOK)
		}
		textUp, textUpOK := tui.ResolveAction(press(tea.KeyUp), tui.ScopeText, tui.ActionAvailability{})
		if textUp != "" || textUpOK {
			t.Fatalf("text up = %s consumed %v", textUp, textUpOK)
		}

		listQ, qOK := tui.ResolveAction(letter("q"), tui.ScopeList, tui.ActionAvailability{})
		if listQ != tui.ActionQuit || !qOK {
			t.Fatalf("list q = %s consumed %v", listQ, qOK)
		}
		textQ, textQOK := tui.ResolveAction(letter("q"), tui.ScopeText, tui.ActionAvailability{})
		if textQ != "" || textQOK {
			t.Fatalf("text q = %s consumed %v", textQ, textQOK)
		}

		back, backOK := tui.ResolveAction(letter("["), tui.ScopeList, tui.ActionAvailability{})
		if back != tui.ActionHistoryBack || !backOK {
			t.Fatalf("history = %s consumed %v", back, backOK)
		}
		textHist, textHistOK := tui.ResolveAction(letter("["), tui.ScopeText, tui.ActionAvailability{})
		if textHist != "" || textHistOK {
			t.Fatalf("text history = %s consumed %v", textHist, textHistOK)
		}

		next, nextOK := tui.ResolveAction(press(tea.KeyTab), tui.ScopeList, tui.ActionAvailability{})
		prev, prevOK := tui.ResolveAction(pressMod(tea.KeyTab, tea.ModShift), tui.ScopeList, tui.ActionAvailability{})
		if next != tui.ActionFocusNext || !nextOK || prev != tui.ActionFocusPrevious || !prevOK {
			t.Fatalf("focus next %s/%v previous %s/%v", next, nextOK, prev, prevOK)
		}

		quit, quitOK := tui.ResolveAction(pressMod('c', tea.ModCtrl), tui.ScopeText, tui.ActionAvailability{
			Disabled: map[tui.ActionID]string{tui.ActionQuit: "busy"},
		})
		if quit != tui.ActionQuit || !quitOK {
			t.Fatalf("ctrl+c = %s consumed %v", quit, quitOK)
		}

		disabled := tui.ActionAvailability{Disabled: map[tui.ActionID]string{tui.ActionReviewOpen: "no target"}}
		got, consumed := tui.ResolveAction(letter("r"), tui.ScopeList, disabled)
		if got != tui.ActionReviewOpen || !consumed {
			t.Fatalf("disabled review = %s consumed %v", got, consumed)
		}
		reason, blocked := disabled.Reason(got)
		if !blocked || reason != "no target" {
			t.Fatalf("reason %q blocked %v", reason, blocked)
		}

		down, hits := dispatchOnce(press(tea.KeyDown))
		if hits != 1 || down != tui.ActionListNext {
			t.Fatalf("down hits %d action %s", hits, down)
		}
		parent, parentHits := dispatchOnce(press(tea.KeyLeft))
		if parentHits != 1 || parent != tui.ActionNavigationParent {
			t.Fatalf("parent hits %d action %s", parentHits, parent)
		}

		dup := append(tui.Registry(), tui.BindingSpec{
			Action:  tui.ActionListNext,
			Scope:   tui.ScopeList,
			Help:    "duplicate",
			Binding: key.NewBinding(key.WithKeys("up")),
		})
		err := tui.ValidateBindings(dup)
		if err == nil || !strings.Contains(err.Error(), "up") || !strings.Contains(err.Error(), "list") {
			t.Fatalf("duplicate error %v", err)
		}
	})
}

func dispatchOnce(msg tea.KeyPressMsg) (tui.ActionID, int) {
	hits := 0
	var id tui.ActionID
	for _, scope := range []tui.InputScope{tui.ScopeList, tui.ScopeText} {
		if hits > 0 {
			break
		}
		got, ok := tui.ResolveAction(msg, scope, tui.ActionAvailability{})
		if ok {
			hits++
			id = got
		}
	}
	return id, hits
}

func press(code rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: code}
}

func pressMod(code rune, mod tea.KeyMod) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: code, Mod: mod}
}

func letter(s string) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: rune(s[0]), Text: s}
}
