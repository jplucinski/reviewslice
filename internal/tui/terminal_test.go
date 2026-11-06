package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/presentation"
	"github.com/jedrz/changegraph/internal/review"
)

func TestResize(t *testing.T) {
	t.Run("sizes", testResizeSizes)
	t.Run("unicode", testResizeUnicode)
	t.Run("ascii", testResizeASCII)
	t.Run("no_color", testResizeNoColor)
	t.Run("keyboard", testResizeKeyboard)
	t.Run("mouse_off", testResizeMouseOff)
	t.Run("mouse_on", testResizeMouseOn)
	t.Run("list_routing", testResizeListRouting)
	t.Run("viewport_routing", testResizeViewportRouting)
	t.Run("quit", testResizeQuit)
	t.Run("ctrl_c", testResizeCtrlC)
	t.Run("signal", testResizeSignal)
	t.Run("bad_size", testResizeBadSize)
	t.Run("release", testResizeRelease)
	t.Run("paste", testResizePaste)
	t.Run("passthrough", testResizePassthrough)
	t.Run("in_flight", testResizeInFlight)
	t.Run("palette_command", testResizePaletteCommand)
}

func testResizeSizes(t *testing.T) {
	s := openResize(t, Profile{Unicode: true, NoColor: true})
	s, _ = drive(t, s, tea.WindowSizeMsg{Width: 120, Height: 40})
	s, _ = drive(t, s, tea.KeyPressMsg{Code: tea.KeyDown})
	s = s.WithScope(ScopeViewport)
	s, _ = drive(t, s, tea.KeyPressMsg{Code: tea.KeyDown})
	before := s.Place()
	if before.Selection != 1 || before.Scroll != 1 || before.ViewY != 1 {
		t.Fatalf("place %+v", before)
	}
	for _, sz := range [][2]int{{80, 24}, {120, 40}, {200, 60}} {
		var cmd tea.Cmd
		s, cmd = drive(t, s, tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		if cmd != nil {
			t.Fatal("resize issued a command")
		}
		got := s.Place()
		if got.Width != sz[0] || got.Height != sz[1] {
			t.Fatalf("size %d %d", got.Width, got.Height)
		}
		if got.Focus != before.Focus || got.Selection != before.Selection || got.Scroll != before.Scroll {
			t.Fatalf("place %+v", got)
		}
		if got.ViewY != before.ViewY || got.ViewX != before.ViewX {
			t.Fatalf("scroll %+v", got)
		}
		if got.HistoryFocus != before.HistoryFocus || got.HistoryScroll != before.HistoryScroll {
			t.Fatalf("history %+v", got)
		}
		if s.Err() != nil {
			t.Fatal(s.Err())
		}
	}
}

func testResizeUnicode(t *testing.T) {
	s := openGlyph(t, Profile{Unicode: true, NoColor: true})
	body := s.View().Content
	if !strings.Contains(body, "zażółć gęślą jaźń") {
		t.Fatalf("missing unicode title\n%s", body)
	}
	if strings.Contains(body, "\x1b") {
		t.Fatal("unicode view has color")
	}
}

func testResizeASCII(t *testing.T) {
	s := openGlyph(t, Profile{Unicode: false, NoColor: true})
	body := s.View().Content
	for _, r := range body {
		if r > 127 {
			t.Fatalf("ascii profile has %#U", r)
		}
	}
	if strings.Contains(body, "zażółć") {
		t.Fatal("ascii profile kept unicode")
	}
}

func testResizeNoColor(t *testing.T) {
	s := openGlyph(t, Profile{Unicode: true, NoColor: true})
	if strings.Contains(s.View().Content, "\x1b") {
		t.Fatal("no-color view has an escape")
	}
	view := s.View()
	if view.BackgroundColor != nil || view.ForegroundColor != nil {
		t.Fatal("no-color view sets a terminal color")
	}
}

func testResizeKeyboard(t *testing.T) {
	s := openResize(t, Profile{Unicode: true, NoColor: true})
	screen := s.Place().Focus
	s, _ = drive(t, s, tea.KeyPressMsg{Code: '[', Text: "["})
	if s.Place().HistoryFocus != "a" || s.Place().Focus != screen {
		t.Fatalf("back %+v", s.Place())
	}
	s, _ = drive(t, s, tea.KeyPressMsg{Code: ']', Text: "]"})
	if s.Place().HistoryFocus != "b" || s.Place().HistoryScroll != 0 || s.Place().Focus != screen {
		t.Fatalf("forward %+v", s.Place())
	}

	s, _ = drive(t, s, tea.KeyPressMsg{Code: tea.KeyDown})
	s, cmd := drive(t, s, tea.KeyPressMsg{Code: tea.KeyEnter})
	s = settle(t, s, cmd)
	if s.Place().Focus != "level:0" {
		t.Fatalf("enter focus %s", s.Place().Focus)
	}
	s, _ = drive(t, s, tea.KeyPressMsg{Code: tea.KeyTab})
	if s.Place().Focus != idCategories {
		t.Fatalf("tab focus %s", s.Place().Focus)
	}
	s, _ = drive(t, s, tea.KeyPressMsg{Code: tea.KeyTab})
	if s.Place().Focus != "level:0" || s.Place().HistoryFocus != "b" {
		t.Fatalf("tab wrap %+v", s.Place())
	}

	s = palette(t, s, "end")
	if s.Place().Selection != 1 {
		t.Fatalf("end selection %d", s.Place().Selection)
	}
	s = palette(t, s, "home")
	if s.Place().Selection != 0 || s.Place().Scroll != 0 {
		t.Fatalf("home %+v", s.Place())
	}
	s = palette(t, s, "panel")
	if s.Place().Focus != idCategories {
		t.Fatalf("panel focus %s", s.Place().Focus)
	}
	s = palette(t, s, "parent")
	if s.Place().Focus != idCategories {
		t.Fatalf("parent focus %s", s.Place().Focus)
	}
	s = palette(t, s, "evidence")
	if s.Place().Evidence != "HEAD" {
		t.Fatalf("evidence %s", s.Place().Evidence)
	}
}

func testResizeMouseOff(t *testing.T) {
	s := openResize(t, Profile{Unicode: true, NoColor: true})
	s = s.WithScope(ScopeViewport)
	before := s.Place()
	s, cmd := drive(t, s, tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	if cmd != nil || s.Place().ViewY != before.ViewY || s.Place().Selection != before.Selection {
		t.Fatalf("wheel changed %+v", s.Place())
	}
	s, cmd = drive(t, s, tea.MouseClickMsg{Button: tea.MouseLeft})
	if cmd != nil || s.Place().Selection != before.Selection {
		t.Fatal("click changed selection")
	}
	if s.View().MouseMode != tea.MouseModeNone {
		t.Fatal("mouse mode enabled")
	}
}

func testResizeMouseOn(t *testing.T) {
	s := openResize(t, Profile{Unicode: true, NoColor: true, Mouse: true})
	s = s.WithScope(ScopeViewport)
	before := s.Place().Selection
	s, cmd := drive(t, s, tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	if cmd != nil || s.Place().ViewY != 1 || s.Place().Selection != before {
		t.Fatalf("wheel %+v", s.Place())
	}
	s, cmd = drive(t, s, tea.MouseClickMsg{Button: tea.MouseLeft})
	if cmd != nil || s.Place().Selection != before || s.Place().ViewY != 1 {
		t.Fatal("click activated a control")
	}
	if s.View().MouseMode != tea.MouseModeCellMotion {
		t.Fatal("mouse mode disabled")
	}
}

func testResizeListRouting(t *testing.T) {
	s := openedColumn(t)
	history := s.Place().HistoryFocus
	s, cmd := drive(t, s, tea.KeyPressMsg{Code: tea.KeyLeft})
	if cmd != nil {
		t.Fatal("parent issued a command")
	}
	if s.Place().Focus != idCategories || s.Place().ViewX != 0 || s.Place().HistoryFocus != history {
		t.Fatalf("list route %+v", s.Place())
	}
}

func testResizeViewportRouting(t *testing.T) {
	s := openedColumn(t).WithScope(ScopeViewport)
	focus := s.Place().Focus
	history := s.Place().HistoryFocus
	selection := s.Place().Selection
	s, _ = drive(t, s, tea.KeyPressMsg{Code: tea.KeyRight})
	s, _ = drive(t, s, tea.KeyPressMsg{Code: tea.KeyLeft})
	got := s.Place()
	if got.ViewX != 0 || got.Focus != focus || got.Selection != selection || got.HistoryFocus != history {
		t.Fatalf("viewport route %+v", got)
	}
	s, _ = drive(t, s, tea.KeyPressMsg{Code: tea.KeyDown})
	if s.Place().ViewY != 1 || s.Place().Selection != selection {
		t.Fatalf("viewport down %+v", s.Place())
	}
}

func testResizeQuit(t *testing.T) {
	worker := &resizeWorker{}
	s := openResize(t, Profile{Unicode: true, NoColor: true}).WithWorker(worker)
	if !s.View().AltScreen || s.View().Cursor != nil || s.View().KeyboardEnhancements.ReportEventTypes {
		t.Fatal("session did not take the terminal")
	}
	s, cmd := drive(t, s, tea.KeyPressMsg{Code: 'q', Text: "q"})
	assertRestored(t, s, cmd, worker)
}

func testResizeCtrlC(t *testing.T) {
	worker := &resizeWorker{}
	s := openResize(t, Profile{Unicode: true, NoColor: true}).WithWorker(worker)
	s, cmd := drive(t, s, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	assertRestored(t, s, cmd, worker)
}

func testResizeSignal(t *testing.T) {
	worker := &resizeWorker{}
	s := openResize(t, Profile{Unicode: true, NoColor: true}).WithWorker(worker)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	held, err := s.OnSignal(ctx)
	if err == nil || held.Restored() {
		t.Fatal("canceled signal restored the terminal")
	}

	got, err := s.OnSignal(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !got.Restored() || got.View().AltScreen || got.View().Cursor == nil || got.View().MouseMode != tea.MouseModeNone {
		t.Fatal("signal left the terminal open")
	}
	if !worker.Running() {
		t.Fatal("signal stopped the worker")
	}

	viaMsg, cmd := drive(t, s, tea.InterruptMsg{})
	if cmd != nil || !viaMsg.Restored() || viaMsg.View().Cursor == nil {
		t.Fatal("interrupt message did not restore the cursor")
	}
}

func testResizeBadSize(t *testing.T) {
	s := openResize(t, Profile{Unicode: true, NoColor: true})
	s, _ = drive(t, s, tea.WindowSizeMsg{Width: 80, Height: 24})
	before := s.Place()
	s, cmd := drive(t, s, tea.WindowSizeMsg{Width: 0, Height: 0})
	if cmd != nil || s.Place().Width != before.Width || s.Place().Height != before.Height || s.Place().Focus != before.Focus {
		t.Fatalf("zero size %+v", s.Place())
	}
	assertCode(t, s.Err(), "TERMINAL_SIZE")
	s, _ = drive(t, s, tea.WindowSizeMsg{Width: -1, Height: 10})
	if s.Place().Width != 80 || s.Place().Height != 24 {
		t.Fatalf("negative size %+v", s.Place())
	}
	assertCode(t, s.Err(), "TERMINAL_SIZE")
}

func testResizeRelease(t *testing.T) {
	s := openResize(t, Profile{Unicode: true, NoColor: true})
	s, _ = drive(t, s, tea.KeyPressMsg{Code: tea.KeyDown})
	before := s.Place()
	s, cmd := drive(t, s, tea.KeyReleaseMsg{Code: tea.KeyDown})
	if cmd != nil || s.Place() != before {
		t.Fatalf("release %+v", s.Place())
	}
}

func testResizePaste(t *testing.T) {
	s := openResize(t, Profile{Unicode: true, NoColor: true})
	before := s.Place()
	s, cmd := drive(t, s, tea.PasteMsg{Content: "q\nenter\n"})
	if cmd != nil || s.Restored() || s.Place() != before {
		t.Fatalf("paste %+v restored %v", s.Place(), s.Restored())
	}
}

func testResizePassthrough(t *testing.T) {
	s := openResize(t, Profile{Unicode: true, NoColor: true})
	before := s.Place()
	for _, code := range []rune{'s', 'q', 'z'} {
		var cmd tea.Cmd
		s, cmd = drive(t, s, tea.KeyPressMsg{Code: code, Mod: tea.ModCtrl})
		if cmd != nil || s.Consumed() || s.Restored() || s.Place() != before {
			t.Fatalf("ctrl+%c consumed %+v", code, s.Place())
		}
	}
}

func testResizeInFlight(t *testing.T) {
	s := openResize(t, Profile{Unicode: true, NoColor: true})
	s, cmd := drive(t, s, tea.KeyPressMsg{Code: tea.KeyEnter, IsRepeat: true})
	if cmd != nil {
		t.Fatal("repeat enter started a command")
	}
	assertCode(t, s.Err(), "IN_FLIGHT")

	s = openResize(t, Profile{Unicode: true, NoColor: true})
	s, _ = drive(t, s, tea.KeyPressMsg{Code: tea.KeyDown})
	s, cmd = drive(t, s, tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("enter produced no command")
	}
	held := s.Place()
	s, cmd = drive(t, s, tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd != nil || s.Place().Focus != held.Focus || s.Place().Selection != held.Selection {
		t.Fatal("in-flight enter ran again")
	}
	assertCode(t, s.Err(), "IN_FLIGHT")
}

func testResizePaletteCommand(t *testing.T) {
	s := openResize(t, Profile{Unicode: true, NoColor: true})
	before := s.Place()
	s, _ = drive(t, s, tea.KeyPressMsg{Code: ':', Text: ":"})
	for _, r := range "nope" {
		s, _ = drive(t, s, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	s, cmd := drive(t, s, tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd != nil || s.Place().Focus != before.Focus || s.Place().Selection != before.Selection {
		t.Fatal("unknown palette command changed the place")
	}
	assertCode(t, s.Err(), "PALETTE_COMMAND")
}

func openResize(t *testing.T, profile Profile) Session {
	t.Helper()
	nav, cmd := NewNavigator(resizeGraph(), nil, engine.SessionID("sess-1")).Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd != nil {
		cmd()
	}
	if nav.State().Focus != "b" {
		t.Fatalf("history start %s", nav.State().Focus)
	}
	return Open(New(engine.SessionID("sess-1"), q39Service()), nav, profile)
}

func openGlyph(t *testing.T, profile Profile) Session {
	t.Helper()
	client := &fakeView{fn: func(ctx context.Context, query presentation.ViewQuery) (presentation.ReviewView, error) {
		if err := ctx.Err(); err != nil {
			return presentation.ReviewView{}, err
		}
		return presentation.ReviewView{
			SessionID:    "sess-1",
			GraphVersion: 1,
			Lens:         query.Lens,
			Entries: []presentation.ViewEntry{{
				Node: presentation.ViewNodeRef{ID: "u-1", Type: review.NodeTypeBehavior, Title: "zażółć gęślą jaźń"},
			}},
		}, nil
	}}
	s := Open(New(engine.SessionID("sess-1"), client), NewNavigator(resizeGraph(), nil, engine.SessionID("sess-1")), profile)
	s, cmd := drive(t, s, tea.KeyPressMsg{Code: tea.KeyEnter})
	return settle(t, s, cmd)
}

func openedColumn(t *testing.T) Session {
	t.Helper()
	s := openResize(t, Profile{Unicode: true, NoColor: true})
	s, _ = drive(t, s, tea.KeyPressMsg{Code: tea.KeyDown})
	s, cmd := drive(t, s, tea.KeyPressMsg{Code: tea.KeyEnter})
	s = settle(t, s, cmd)
	if s.Place().Focus != "level:0" {
		t.Fatalf("column focus %s", s.Place().Focus)
	}
	return s
}

func palette(t *testing.T, s Session, command string) Session {
	t.Helper()
	var cmd tea.Cmd
	s, cmd = drive(t, s, tea.KeyPressMsg{Code: ':', Text: ":"})
	if cmd != nil {
		t.Fatal("palette open issued a command")
	}
	for _, r := range command {
		s, cmd = drive(t, s, tea.KeyPressMsg{Code: r, Text: string(r)})
		if cmd != nil {
			t.Fatal("palette text issued a command")
		}
	}
	s, cmd = drive(t, s, tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd != nil {
		t.Fatal("palette command issued a command")
	}
	if s.Err() != nil {
		t.Fatal(s.Err())
	}
	return s
}

func settle(t *testing.T, s Session, cmd tea.Cmd) Session {
	t.Helper()
	if cmd == nil {
		t.Fatal("missing command")
	}
	s, extra := drive(t, s, cmd())
	if extra != nil {
		t.Fatal("fetch requested another command")
	}
	return s
}

func drive(t *testing.T, s Session, msg tea.Msg) (Session, tea.Cmd) {
	t.Helper()
	next, cmd := s.Update(msg)
	got, ok := next.(Session)
	if !ok {
		t.Fatalf("model %T", next)
	}
	return got, cmd
}

func assertRestored(t *testing.T, s Session, cmd tea.Cmd, worker *resizeWorker) {
	t.Helper()
	if cmd == nil {
		t.Fatal("quit produced no command")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("quit command did not quit")
	}
	view := s.View()
	if !s.Restored() || view.AltScreen || view.Cursor == nil || view.MouseMode != tea.MouseModeNone {
		t.Fatal("terminal was not restored")
	}
	if !worker.Running() {
		t.Fatal("quit stopped the worker")
	}
}

func assertCode(t *testing.T, err error, code string) {
	t.Helper()
	var te *TerminalError
	if !errors.As(err, &te) || te.Code != code || te.Detail == "" || te.Next == "" {
		t.Fatalf("err %v", err)
	}
}

func resizeGraph() presentation.NavigationState {
	return presentation.NavigationState{
		Lens: "behavior",
		Graph: review.Graph{
			SchemaVersion: "1.0",
			GraphID:       "g-resize",
			Nodes: []review.Node{
				{ID: "a", Type: review.NodeTypeBehavior, Title: "A"},
				{ID: "b", Type: review.NodeTypeBehavior, Title: "B"},
			},
			Edges: []review.Edge{{ID: "ab", FromID: "a", ToID: "b"}},
		},
		GraphPath: []review.NodeID{"a"},
		Focus:     "a",
	}
}

type resizeWorker struct{}

func (w *resizeWorker) Running() bool { return true }
