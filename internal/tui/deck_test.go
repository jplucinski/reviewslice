package tui

import (
	"context"
	"errors"
	"fmt"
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
		Path:   "A.java",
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
	if !strings.Contains(deckText(m), "Rationale") {
		t.Fatalf("decision %s", deckText(m))
	}
	if g.Nodes[0].Summary != "adds A" {
		t.Fatal("r changed the summary")
	}
	if !strings.Contains(deckText(m), "human_review") || !strings.Contains(deckText(m), "Save") {
		t.Fatalf("decision controls %s", deckText(m))
	}
}

func TestDeckEngineErrorShortViewport(t *testing.T) {
	m := openDeck(t)
	m = deckSize(t, m, 40, 14)
	m = deckKey(t, m, 'r')
	m = deckFocus(t, m, "rationale")
	for _, c := range "kept" {
		m = deckPress(t, m, tea.KeyPressMsg{Code: c, Text: string(c)})
	}
	m = deckFocus(t, m, fieldSave)
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(DeckModel)
	if cmd == nil {
		t.Fatal("save did not submit")
	}
	next, _ = m.Update(EngineMsg{Err: errors.New("engine save failed")})
	m = next.(DeckModel)
	body := deckText(m)
	if !strings.Contains(body, "engine save failed") || !strings.Contains(body, "kept") {
		t.Fatalf("error not on screen %s", body)
	}
}

func TestRationaleNewlineStaysInFrame(t *testing.T) {
	const h = 16
	m := openDeck(t)
	m = deckSize(t, m, 40, h)
	m = deckKey(t, m, 'r')
	m = deckFocus(t, m, fieldRationale)
	m = deckPress(t, m, tea.KeyPressMsg{Code: 'a', Text: "a"})
	m = deckPress(t, m, tea.KeyPressMsg{Code: tea.KeyEnter, Text: "\n"})
	m = deckPress(t, m, tea.KeyPressMsg{Code: 'b', Text: "b"})
	body := deckText(m)
	lines := strings.Split(body, "\n")
	if len(lines) != h {
		t.Fatalf("height %d lines %d", h, len(lines))
	}
	if !strings.Contains(lines[h-1], "tab field") {
		t.Fatalf("footer %q", lines[h-1])
	}
}

func TestDecisionTabSaveVisibleTwoLineTitle(t *testing.T) {
	m := openDeck(t)
	m.graph.Nodes[0].Title = strings.Repeat("WideTitle", 6)
	m = deckSize(t, m, 24, 12)
	m = deckKey(t, m, 'r')
	for i := 0; i < 16; i++ {
		if m.form != nil && m.form.FocusID() == fieldSave {
			break
		}
		m = deckPress(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
	}
	if m.form == nil || m.form.FocusID() != fieldSave {
		t.Fatalf("focus %q", m.form.FocusID())
	}
	if !strings.Contains(deckText(m), "Save") {
		t.Fatalf("save off screen %s", deckText(m))
	}
}

func TestDecisionErrorEndVisibleShortViewport(t *testing.T) {
	m := openDeck(t)
	m = deckSize(t, m, 30, 12)
	m = deckKey(t, m, 'r')
	m = deckFocus(t, m, fieldRationale)
	m = deckPress(t, m, tea.KeyPressMsg{Code: 'x', Text: "x"})
	m = deckFocus(t, m, fieldSave)
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(DeckModel)
	if cmd == nil {
		t.Fatal("no submit")
	}
	errText := "engine save failed end-marker"
	next, _ = m.Update(EngineMsg{Err: errors.New(errText)})
	m = next.(DeckModel)
	if !strings.Contains(deckText(m), "end-marker") {
		t.Fatalf("error tail missing %s", deckText(m))
	}
}

func TestDecisionCtrlCShowsQuitConfirm(t *testing.T) {
	m := openDeck(t)
	m = deckSize(t, m, 40, 14)
	m = deckKey(t, m, 'r')
	m = deckFocus(t, m, fieldRationale)
	m = deckPress(t, m, tea.KeyPressMsg{Code: 'z', Text: "z"})
	m = deckPress(t, m, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if !strings.Contains(deckText(m), "Odrzucić zmiany i wyjść") {
		t.Fatalf("confirm missing %s", deckText(m))
	}
}

func TestDecisionRationaleTypesR(t *testing.T) {
	m := openDeck(t)
	m = deckSize(t, m, 40, 14)
	m = deckKey(t, m, 'r')
	m = deckFocus(t, m, fieldRationale)
	for _, ch := range "risk" {
		m = deckPress(t, m, tea.KeyPressMsg{Code: ch, Text: string(ch)})
	}
	if m.form == nil {
		t.Fatal("form closed")
	}
	if m.form.Text(fieldRationale) != "risk" {
		t.Fatalf("rationale %q", m.form.Text(fieldRationale))
	}
}

func TestEscClosesDirtyDecisionForm(t *testing.T) {
	m := openDeck(t)
	m = deckSize(t, m, 40, 14)
	m = deckKey(t, m, 'r')
	m = deckFocus(t, m, fieldRationale)
	m = deckPress(t, m, tea.KeyPressMsg{Code: 'x', Text: "x"})
	m = deckPress(t, m, tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.form != nil {
		t.Fatal("esc kept dirty form open")
	}
	if !strings.Contains(deckText(m), "target") {
		t.Fatalf("browse %s", deckText(m))
	}
}

func TestResizeKeepsHunkTopSourceLine(t *testing.T) {
	snap := review.SnapshotRef{RepoID: "repo", BaseSHA: "aaa", HeadSHA: "bbb"}
	var beforeB, afterB strings.Builder
	for i := 0; i < 31; i++ {
		fmt.Fprintf(&beforeB, "a%02d\n", i)
		fmt.Fprintf(&afterB, "b%02d\n", i)
	}
	g := walk.BaseGraph(snap, []walk.Indexed{{
		Path: "Tall.java", Before: &walk.SideText{Hash: "0", Text: beforeB.String()},
		After: &walk.SideText{Hash: "1", Text: afterB.String()},
	}})
	g.Nodes[1].Summary = "tall"
	blobs := map[string]walk.Blob{"f1": {Before: beforeB.String(), After: afterB.String()}}
	m := NewDeck(DeckInput{
		SessionID: "sess", Graph: g, Blobs: blobs,
		Form: FormInput{Ctx: context.Background(), SessionID: "sess", ActorID: "human", Target: "ch", Snapshot: snap, Version: 2, Commands: deckCommands{}},
	})
	m = deckSize(t, m, 30, 10)
	m = deckKey(t, m, tea.KeyDown)
	for i := 0; i < 40; i++ {
		if m.offset > 0 && m.anchor.Line > 1 {
			break
		}
		m = deckKey(t, m, tea.KeyDown)
	}
	if m.offset == 0 || m.anchor.Line <= 1 {
		t.Fatalf("did not scroll hunk offset=%d line=%d side=%q", m.offset, m.anchor.Line, m.anchor.LineSide)
	}
	savedLine, savedSide, savedOffset := m.anchor.Line, m.anchor.LineSide, m.offset
	m = deckSize(t, m, 50, 12)
	if m.anchor.Line != savedLine || m.anchor.LineSide != savedSide {
		t.Fatalf("anchor after resize line=%d/%d side=%q/%q", m.anchor.Line, savedLine, m.anchor.LineSide, savedSide)
	}
	if m.offset == 0 && savedOffset > 0 {
		t.Fatalf("resize snapped offset to 0, view:\n%s", deckText(m))
	}
}

func TestEscClampsBrowseDecisionOffset(t *testing.T) {
	m := openDeck(t)
	m = deckSize(t, m, 40, 12)
	m = deckKey(t, m, 'r')
	for i := 0; i < 8; i++ {
		m = deckPress(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
	}
	if m.offset <= 0 {
		t.Fatal("tab did not scroll form")
	}
	closed := deckPress(t, m, tea.KeyPressMsg{Code: tea.KeyEsc})
	if closed.form != nil {
		t.Fatal("form still open")
	}
	if closed.offset != 0 {
		t.Fatalf("offset %d", closed.offset)
	}
	if !strings.Contains(deckText(closed), "target") {
		t.Fatalf("browse %s", deckText(closed))
	}
}

func TestDeckEngineError(t *testing.T) {
	m := openDeck(t)
	m = deckKey(t, m, 'r')
	m = deckFocus(t, m, "rationale")
	for _, c := range "kept" {
		m = deckPress(t, m, tea.KeyPressMsg{Code: c, Text: string(c)})
	}
	m = deckFocus(t, m, "save")
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(DeckModel)
	if cmd == nil {
		t.Fatal("save did not submit")
	}
	next, _ = m.Update(EngineMsg{Err: errors.New("engine save failed")})
	m = next.(DeckModel)
	body := deckText(m)
	if !strings.Contains(body, "engine save failed") || !strings.Contains(body, "kept") || !strings.Contains(body, "human_review") || !strings.Contains(body, "Save") {
		t.Fatalf("error view %s", body)
	}
}

func TestDeckEscReleasesKeys(t *testing.T) {
	m := openDeck(t)
	m = deckKey(t, m, 'r')
	held := deckKey(t, m, tea.KeyDown)
	if !strings.Contains(deckText(held), "Save") {
		t.Fatalf("down left the form: %s", deckText(held))
	}
	closed := deckPress(t, held, tea.KeyPressMsg{Code: tea.KeyEsc})
	if closed.form != nil {
		t.Fatal("esc kept the form open")
	}
	if !strings.Contains(deckText(closed), "Rationale") || !strings.Contains(deckText(closed), "Save") {
		t.Fatalf("esc changed decision page: %s", deckText(closed))
	}
	moved := deckKey(t, closed, tea.KeyUp)
	if deckText(moved) == deckText(closed) {
		t.Fatal("up did not move after esc")
	}
}

func openDeck(t *testing.T) DeckModel {
	t.Helper()
	snap := review.SnapshotRef{RepoID: "repo", BaseSHA: "aaa", HeadSHA: "bbb"}
	g := walk.BaseGraph(snap, []walk.Indexed{{
		Path:   "A.java",
		Before: &walk.SideText{Hash: "0"},
		After:  &walk.SideText{Hash: "1"},
	}})
	g.Nodes[0].Summary = "adds A"
	blobs := map[string]walk.Blob{"f1": {Before: "class A {}", After: "class A { int x; }"}}
	m := NewDeck(DeckInput{
		SessionID: "sess", Graph: g, Blobs: blobs,
		Form: FormInput{Ctx: context.Background(), SessionID: "sess", ActorID: "human", Target: "ch", Snapshot: snap, Version: 2, Commands: deckCommands{}},
	})
	return deckSize(t, m, 40, 16)
}

func deckPress(t *testing.T, m DeckModel, msg tea.Msg) DeckModel {
	t.Helper()
	next, _ := m.Update(msg)
	return next.(DeckModel)
}

func deckFocus(t *testing.T, m DeckModel, id string) DeckModel {
	t.Helper()
	for i := 0; i < 12; i++ {
		if m.form != nil && m.form.FocusID() == id {
			return m
		}
		m = deckPress(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
	}
	t.Fatalf("focus did not reach %s", id)
	return m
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

func TestDeckQuit(t *testing.T) {
	m := openDeck(t)
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'q', Text: "q"})
	if cmd == nil {
		t.Fatal("q did not quit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("q did not quit the TUI")
	}
	_, cmd = m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if cmd == nil {
		t.Fatal("ctrl+c did not quit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("ctrl+c did not quit the TUI")
	}
}

func TestDeckUserWalk(t *testing.T) {
	g, blobs := walk.DemoReview()
	m := NewDeck(DeckInput{
		SessionID: "demo", Graph: g, Blobs: blobs,
		Form: FormInput{Ctx: context.Background(), SessionID: "demo", ActorID: "human", Target: "ch", Snapshot: g.Snapshot, Version: 1, Commands: deckCommands{}},
	})
	m = deckSize(t, m, 80, 24)
	view := m.View()
	if !view.AltScreen || view.MouseMode != tea.MouseModeCellMotion {
		t.Fatal("deck is not full screen")
	}
	if !strings.Contains(view.Content, "summary") || !strings.Contains(view.Content, "1/6") || !strings.Contains(view.Content, "Demo") {
		t.Fatalf("start %s", view.Content)
	}
	held := deckKey(t, m, tea.KeyUp)
	if deckText(held) != deckText(m) {
		t.Fatal("up left the first card")
	}
	m = deckKey(t, m, tea.KeyDown)
	if !strings.Contains(deckText(m), "risk") || !strings.Contains(deckText(m), "2/6") || !strings.Contains(deckText(m), "Null z load") {
		t.Fatalf("down %s", deckText(m))
	}
	m = deckPress(t, m, tea.KeyPressMsg{Code: 'j', Text: "j"})
	if !strings.Contains(deckText(m), "question") || !strings.Contains(deckText(m), "3/6") || !strings.Contains(deckText(m), "Jednostka total") {
		t.Fatalf("j %s", deckText(m))
	}
	m = deckPress(t, m, tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	if !strings.Contains(deckText(m), "Order.java") || !strings.Contains(deckText(m), "4/6") || !strings.Contains(deckText(m), "DIFF") || !strings.Contains(deckText(m), "int total") {
		t.Fatalf("wheel %s", deckText(m))
	}
	m = deckPress(t, m, tea.KeyPressMsg{Code: 'k', Text: "k"})
	if !strings.Contains(deckText(m), "question") || !strings.Contains(deckText(m), "3/6") {
		t.Fatalf("k %s", deckText(m))
	}
}

func TestDeckScrollsATallHunk(t *testing.T) {
	t.Helper()
	snap := review.SnapshotRef{RepoID: "repo", BaseSHA: "aaa", HeadSHA: "bbb"}
	var beforeB, afterB strings.Builder
	for i := 0; i < 31; i++ {
		fmt.Fprintf(&beforeB, "a%02d\n", i)
		fmt.Fprintf(&afterB, "b%02d\n", i)
	}
	before := beforeB.String()
	after := afterB.String()
	g := walk.BaseGraph(snap, []walk.Indexed{{
		Path:   "Tall.java",
		Before: &walk.SideText{Hash: "0", Text: before},
		After:  &walk.SideText{Hash: "1", Text: after},
	}})
	g.Nodes[1].Summary = "tall"
	blobs := map[string]walk.Blob{"f1": {Before: before, After: after}}
	m := NewDeck(DeckInput{
		SessionID: "sess", Graph: g, Blobs: blobs,
		Form: FormInput{Ctx: context.Background(), SessionID: "sess", ActorID: "human", Target: "ch", Snapshot: snap, Version: 2, Commands: deckCommands{}},
	})
	m = deckSize(t, m, 20, 10)
	m = deckKey(t, m, tea.KeyDown)
	view := deckText(m)
	if !strings.Contains(view, "Tall.java") || strings.Contains(view, "b30") {
		t.Fatalf("before scroll %s", view)
	}
	for i := 0; i < 80; i++ {
		if strings.Contains(deckText(m), "b30") {
			break
		}
		m = deckKey(t, m, tea.KeyDown)
	}
	if !strings.Contains(deckText(m), "b30") {
		t.Fatal("last change line never appeared")
	}
	for i := 0; i < 120; i++ {
		body := deckText(m)
		if strings.Contains(body, "decision") && strings.Contains(body, "3/3") {
			break
		}
		m = deckPress(t, m, tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	}
	seen := func(body string) bool {
		return strings.Contains(body, "Rationale") && strings.Contains(body, "Save")
	}
	body := deckText(m)
	for i := 0; i < 15 && !seen(body); i++ {
		m = deckKey(t, m, tea.KeyDown)
		body = deckText(m)
	}
	if !seen(body) {
		t.Fatalf("decision page %s", body)
	}
	if m.form != nil {
		t.Fatal("decision page opened the form")
	}
}

func TestSummaryMultiLineBody(t *testing.T) {
	snap := review.SnapshotRef{RepoID: "repo", BaseSHA: "aaa", HeadSHA: "bbb"}
	g := walk.BaseGraph(snap, []walk.Indexed{{
		Path: "X.java", Before: &walk.SideText{Hash: "0"}, After: &walk.SideText{Hash: "1"},
	}})
	g.Nodes[0].Title = "Title"
	g.Nodes[0].Summary = "line two\nline three"
	m := NewDeck(DeckInput{
		SessionID: "sess", Graph: g, Blobs: map[string]walk.Blob{},
		Form: FormInput{Ctx: context.Background(), SessionID: "sess", ActorID: "human", Target: "ch", Snapshot: snap, Version: 2, Commands: deckCommands{}},
	})
	m = deckSize(t, m, 50, 16)
	body := deckText(m)
	if !strings.Contains(body, "line two") || !strings.Contains(body, "line three") || !strings.Contains(body, "files  1 files") {
		t.Fatalf("summary %s", body)
	}
	if strings.Contains(body, "files  line two") {
		t.Fatal("summary lines mislabeled as files")
	}
}

func TestFormTabScrollsSaveOntoScreen(t *testing.T) {
	m := openDeck(t)
	m = deckSize(t, m, 40, 12)
	m = deckKey(t, m, 'r')
	for i := 0; i < 12; i++ {
		if m.form != nil && m.form.FocusID() == fieldSave {
			break
		}
		m = deckPress(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
	}
	if m.form == nil || m.form.FocusID() != fieldSave {
		t.Fatalf("focus %q", m.form.FocusID())
	}
	if !strings.Contains(deckText(m), "Save") {
		t.Fatalf("save off screen %s", deckText(m))
	}
}

func TestDecisionPageBeforeFormAndAfterEsc(t *testing.T) {
	m := openDeck(t)
	for i := 0; i < 8; i++ {
		m = deckPress(t, m, tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	}
	body := deckText(m)
	if !strings.Contains(body, "decision") || !strings.Contains(body, "Rationale") || !strings.Contains(body, "target") {
		t.Fatalf("decision browse %s", body)
	}
	m = deckKey(t, m, 'r')
	if m.form == nil || !strings.Contains(deckText(m), "Rationale") {
		t.Fatalf("r open %s", deckText(m))
	}
	m = deckPress(t, m, tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.form != nil {
		t.Fatal("esc kept form")
	}
	if !strings.Contains(deckText(m), "Rationale") || !strings.Contains(deckText(m), "Save") {
		t.Fatalf("after esc %s", deckText(m))
	}
}

func TestCrossUpLandsAtOffsetZero(t *testing.T) {
	m := openDeck(t)
	m = deckKey(t, m, tea.KeyDown)
	for i := 0; i < 20; i++ {
		m = deckKey(t, m, tea.KeyDown)
	}
	m = deckPress(t, m, tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	if !strings.Contains(deckText(m), "decision") {
		t.Fatalf("expected decision got %s", deckText(m))
	}
	m = deckKey(t, m, tea.KeyUp)
	if !strings.Contains(deckText(m), "A.java") {
		t.Fatalf("back to hunk %s", deckText(m))
	}
	if m.offset != 0 {
		t.Fatalf("offset %d", m.offset)
	}
}

func TestSpaceAtBottomOpensNextCard(t *testing.T) {
	m := openDeck(t)
	for i := 0; i < 50; i++ {
		if strings.Contains(deckText(m), "decision") {
			break
		}
		m = deckPress(t, m, tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	}
	if !strings.Contains(deckText(m), "decision") {
		t.Fatal("space never reached decision")
	}
}

func TestVThenResizeKeepsTopSourceLine(t *testing.T) {
	snap := review.SnapshotRef{RepoID: "repo", BaseSHA: "aaa", HeadSHA: "bbb"}
	g := walk.BaseGraph(snap, []walk.Indexed{{
		Path: "Mix.java", Before: &walk.SideText{Hash: "0", Text: "keep\nold\n"},
		After: &walk.SideText{Hash: "1", Text: "keep\nnew\n"},
	}})
	g.Nodes[1].Summary = "mix"
	blobs := map[string]walk.Blob{"f1": {Before: "keep\nold\n", After: "keep\nnew\n"}}
	m := NewDeck(DeckInput{
		SessionID: "sess", Graph: g, Blobs: blobs,
		Form: FormInput{Ctx: context.Background(), SessionID: "sess", ActorID: "human", Target: "ch", Snapshot: snap, Version: 2, Commands: deckCommands{}},
	})
	m = deckSize(t, m, 30, 12)
	m = deckKey(t, m, tea.KeyDown)
	m = deckKey(t, m, 'v')
	if m.offset != 0 {
		t.Fatalf("v offset %d", m.offset)
	}
	small := deckText(m)
	m = deckSize(t, m, 50, 12)
	large := deckText(m)
	if !strings.Contains(large, "keep") || large == small {
		t.Fatalf("resize lost top line %q vs %q", large, small)
	}
	if m.offset != 0 {
		t.Fatalf("resize offset %d", m.offset)
	}
}
