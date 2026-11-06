package tui_test

import (
	"context"
	"strings"
	"testing"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/presentation"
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

	t.Run("scopes", func(t *testing.T) {
		if err := tui.ValidateBindings(tui.Registry()); err != nil {
			t.Fatal(err)
		}
		avail := tui.ActionAvailability{}

		listLeft, listOK := tui.ResolveAction(press(tea.KeyLeft), tui.ScopeList, avail)
		viewLeft, viewOK := tui.ResolveAction(press(tea.KeyLeft), tui.ScopeViewport, avail)
		if listLeft != tui.ActionNavigationParent || !listOK || viewLeft != tui.ActionViewportLeft || !viewOK {
			t.Fatalf("left list %s/%v viewport %s/%v", listLeft, listOK, viewLeft, viewOK)
		}
		once, onceOK := tui.DispatchAction(press(tea.KeyLeft), tui.KeyContext{Panel: tui.ScopeViewport}, avail)
		if !onceOK || once != tui.ActionViewportLeft {
			t.Fatalf("viewport left dispatched %s consumed %v", once, onceOK)
		}

		modal, modalOK := tui.DispatchAction(letter("r"), tui.KeyContext{Modal: tui.ScopeConfirm, Panel: tui.ScopeList}, avail)
		if !modalOK || modal != "" {
			t.Fatalf("confirm letter %s consumed %v", modal, modalOK)
		}
		if got, _ := tui.ResolveAction(letter("r"), tui.ScopeList, avail); got != tui.ActionReviewOpen {
			t.Fatalf("list r %s", got)
		}
		for _, ch := range []string{"y", "n", "q"} {
			got, consumed := tui.DispatchAction(letter(ch), tui.KeyContext{Modal: tui.ScopeConfirm, Panel: tui.ScopeList}, avail)
			if !consumed || got != "" {
				t.Fatalf("confirm %s action %s consumed %v", ch, got, consumed)
			}
		}

		helpR, helpOK := tui.DispatchAction(letter("r"), tui.KeyContext{Modal: tui.ScopeHelp, Panel: tui.ScopeList}, avail)
		if !helpOK || helpR == tui.ActionReviewOpen {
			t.Fatalf("help r %s consumed %v", helpR, helpOK)
		}

		for _, ch := range strings.Split("q:rwa/bx?[]", "") {
			if ch == "" {
				continue
			}
			got, consumed := tui.DispatchAction(letter(ch), tui.KeyContext{Field: tui.ScopeSearch, Panel: tui.ScopeList}, avail)
			if consumed || got != "" {
				t.Fatalf("search %q action %s consumed %v", ch, got, consumed)
			}
		}
		cursor, cursorOK := tui.ResolveAction(press(tea.KeyLeft), tui.ScopeSearch, avail)
		if cursor != tui.ActionSearchCursorLeft || !cursorOK {
			t.Fatalf("search left %s %v", cursor, cursorOK)
		}
		del, delOK := tui.ResolveAction(press(tea.KeyBackspace), tui.ScopeSearch, avail)
		if del != tui.ActionSearchDeleteBack || !delOK {
			t.Fatalf("search backspace %s %v", del, delOK)
		}

		enter := press(tea.KeyEnter)
		if got, ok := tui.ResolveAction(enter, tui.ScopeFormField, avail); got != tui.ActionFormNext || !ok {
			t.Fatalf("form field enter %s %v", got, ok)
		}
		if got, ok := tui.ResolveAction(enter, tui.ScopeFormRationale, avail); got != tui.ActionFormNewline || !ok {
			t.Fatalf("rationale enter %s %v", got, ok)
		}
		if got, ok := tui.ResolveAction(enter, tui.ScopeFormButton, avail); got != tui.ActionFormActivate || !ok {
			t.Fatalf("button enter %s %v", got, ok)
		}
		viewEnter, viewEnterOK := tui.DispatchAction(enter, tui.KeyContext{Panel: tui.ScopeViewport}, avail)
		if !viewEnterOK || viewEnter != "" {
			t.Fatalf("viewport enter %s consumed %v", viewEnter, viewEnterOK)
		}

		for _, ctx := range []tui.KeyContext{
			{Field: tui.ScopeSearch, Panel: tui.ScopeList},
			{Field: tui.ScopeFormField},
			{Field: tui.ScopeFormRationale},
			{Modal: tui.ScopeConfirm, Panel: tui.ScopeList},
			{Modal: tui.ScopeHelp},
			{Panel: tui.ScopeViewport},
		} {
			got, consumed := tui.DispatchAction(pressMod('c', tea.ModCtrl), ctx, avail)
			if got != tui.ActionQuit || !consumed {
				t.Fatalf("ctrl+c %+v = %s consumed %v", ctx, got, consumed)
			}
		}
		if tui.GuardedQuit(func() bool { return false }) != nil {
			t.Fatal("refusing guard issued quit")
		}
		if tui.GuardedQuit(func() bool { return false }) != nil {
			t.Fatal("second ctrl+c forced quit")
		}
		if tui.GuardedQuit(nil) == nil {
			t.Fatal("nil guard blocked quit")
		}

		screen := tui.New(engine.SessionID("s"), idleClient{})
		before := screen.View().Content
		next, cmd := screen.Update(tea.PasteMsg{Content: "q:rwa/bx?[]"})
		if cmd != nil {
			t.Fatal("paste issued a command")
		}
		pasted := next.(tui.Model)
		if pasted.View().Content != before {
			t.Fatal("paste changed the screen")
		}
		scoped := pasted.WithInputScope(tui.ScopeViewport)
		moved, cmd := scoped.Update(press(tea.KeyLeft))
		if cmd != nil {
			t.Fatal("viewport left issued a command")
		}
		body := moved.(tui.Model).View().Content
		if !strings.Contains(body, "focus:categories") {
			t.Fatalf("viewport left changed the list:\n%s", body)
		}
	})
}

type idleClient struct{}

func (idleClient) GetView(context.Context, presentation.ViewQuery) (presentation.ReviewView, error) {
	return presentation.ReviewView{}, nil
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
