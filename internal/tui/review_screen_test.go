package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/walk"
)

func TestReviewScreenStartsOnTheChangedLine(t *testing.T) {
	g, blobs := walk.DemoReview()
	m := NewReview(g, blobs)
	if m.category != "Zachowanie" || m.fileTitle() != "Order.java" {
		t.Fatalf("start %s %s", m.category, m.fileTitle())
	}
	if m.sentence() == "" || m.scroll[m.fileID] == 0 && !rowHasTotal(m) {
		t.Fatalf("scroll %d sentence %q", m.scroll[m.fileID], m.sentence())
	}
	if !rowHasTotal(m) {
		t.Fatalf("total not in view row %d", m.scroll[m.fileID])
	}
	start := m.sentence()
	if !strings.Contains(start, "Checkout zapisuje kwotę") {
		t.Fatalf("start sentence %q", start)
	}
	next := m.CycleCategory(-1)
	if next.category != "Cel" || next.fileTitle() != "Order.java" {
		t.Fatalf("cel %s %s", next.category, next.fileTitle())
	}
	if !strings.Contains(next.sentence(), "Checkout zapisuje kwotę") {
		t.Fatalf("cel row 0 %q", next.sentence())
	}
	intent := next.Move(1)
	if intent.sentence() == start {
		t.Fatal("cel intent sentence did not change")
	}
	back := intent.CycleCategory(1)
	opened := back.OpenRisks()
	if !opened.risksOpen || opened.fileTitle() != "Order.java" {
		t.Fatalf("risks %+v", opened.risksOpen)
	}
	closed := opened.CloseRisks()
	if closed.risksOpen || closed.scroll[closed.fileID] != opened.scroll[opened.fileID] {
		t.Fatal("close dropped the scroll")
	}
	_ = g
	_ = review.NodeTypeBehavior
}

func TestReviewScreenShowsTheFileBesideBothSides(t *testing.T) {
	g, blobs := walk.DemoReview()
	body := NewReview(g, blobs).Render()
	if !strings.Contains(body, "Checkout zapisuje kwotę") || !strings.Contains(body, "Order.java") {
		t.Fatalf("frame %s", body)
	}
	if !strings.Contains(body, "!") || !strings.Contains(body, "int total") {
		t.Fatalf("change %s", body)
	}
	arch := NewReview(g, blobs).CycleCategory(1)
	body = arch.Render()
	if arch.category != "Architektura" || !strings.Contains(body, "Kontroler i porty") || !strings.Contains(body, "CheckoutController trzyma serwis") {
		t.Fatalf("architecture %s", body)
	}
	if arch.fileTitle() != "CheckoutController.java" {
		t.Fatalf("architecture file %s", arch.fileTitle())
	}
	fresh := NewReview(g, blobs)
	for fresh.fileTitle() != "OrderService.java" {
		fresh = fresh.Move(1)
	}
	newFile := fresh.Render()
	if !strings.Contains(newFile, "Tego pliku wcześniej nie było") {
		t.Fatalf("new file %s", newFile)
	}
}

func TestReviewScreenMoveKeepsFileWithRisks(t *testing.T) {
	g, blobs := walk.DemoReview()
	m := NewReview(g, blobs)
	if m.fileID != "f01" || m.fileTitle() != "Order.java" {
		t.Fatalf("start file %s %s", m.fileID, m.fileTitle())
	}
	onOrder := m.OpenRisks()
	if !strings.Contains(onOrder.sentence(), "Order.total") {
		t.Fatalf("order risk sentence %q", onOrder.sentence())
	}
	onService := onOrder.CloseRisks().Move(1)
	if onService.fileTitle() != "OrderService.java" || onService.fileID != "f02" || onService.row != 1 {
		t.Fatalf("move file %s row %d title %s", onService.fileID, onService.row, onService.fileTitle())
	}
	opened := onService.OpenRisks()
	if !strings.Contains(opened.sentence(), "OrderService.load") {
		t.Fatalf("service risk sentence %q", opened.sentence())
	}
	noNotes := opened.CloseRisks()
	for noNotes.fileTitle() != "OrderLine.java" {
		noNotes = noNotes.Move(1)
	}
	empty := noNotes.OpenRisks()
	if empty.sentence() != m.changeSummary {
		t.Fatalf("no notes %q", empty.sentence())
	}
	_ = review.NodeTypeRisk
}

func TestReviewScreenRisksColumnReplacesListAtMidWidth(t *testing.T) {
	g, blobs := walk.DemoReview()
	body := NewReview(g, blobs).OpenRisks().Resize(100, 30).Render()
	if strings.Contains(body, "Zachowanie") {
		t.Fatalf("list category leaked %s", body)
	}
	if !strings.Contains(body, "int total") || !strings.Contains(body, "!") {
		t.Fatalf("code sides missing %s", body)
	}
	lines := strings.Split(strings.TrimRight(body, "\n"), "\n")
	if len(lines) == 0 || !strings.HasPrefix(lines[0], "Order.java, ") {
		t.Fatalf("mid-width sentence %q", lines[0])
	}
	hasNote := strings.Contains(body, "Jednostka total") || strings.Contains(body, "Waluta domyślna")
	if !hasNote && !strings.Contains(body, "brak") {
		t.Fatalf("expected f01 note title or brak %s", body)
	}
}

func TestReviewScreenKeysKeepTheCode(t *testing.T) {
	g, blobs := walk.DemoReview()
	m := NewReview(g, blobs)
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	m = next.(ReviewScreen)
	body := m.Render()
	if !m.risksOpen || !strings.Contains(body, "Order.java") || !strings.Contains(body, "int total") {
		t.Fatalf("right hid the code %s", body)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	m = next.(ReviewScreen)
	if m.risksOpen {
		t.Fatal("left left the risks column open")
	}
	narrow := m.Resize(70, 24)
	if strings.Count(narrow.Render(), "int total") == 0 {
		t.Fatal("narrow view dropped the code")
	}
	code, _ := narrow.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	code, _ = code.(ReviewScreen).Update(tea.KeyPressMsg{Code: tea.KeyTab})
	list := code.(ReviewScreen)
	if list.focus != focusList {
		t.Fatalf("tab cycle focus %d", list.focus)
	}
	nextFile := list.Move(1)
	if nextFile.fileTitle() != "OrderService.java" || nextFile.fileID != "f02" {
		t.Fatalf("narrow list move %s", nextFile.fileTitle())
	}
	next, _ = nextFile.Update(keyString("["))
	m = next.(ReviewScreen)
	if m.category != "Cel" {
		t.Fatalf("category %s", m.category)
	}
	side, _ := m.Resize(70, 24).Update(tea.KeyPressMsg{Code: tea.KeyTab})
	side, _ = side.(ReviewScreen).Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	shown := side.(ReviewScreen)
	if shown.showAfter {
		t.Fatal("left on the code did not show the before side")
	}
}

func TestReviewScreenRisksNoteRowSeparateFromList(t *testing.T) {
	g, blobs := walk.DemoReview()
	m := NewReview(g, blobs).Resize(120, 36)
	listRow := m.row
	open := m.OpenRisks()
	if open.row != listRow || open.noteRow != 0 {
		t.Fatalf("list row %d note %d", open.row, open.noteRow)
	}
	noted := open.Move(1)
	if noted.row != listRow || noted.noteRow != 1 {
		t.Fatalf("note move list %d note %d", noted.row, noted.noteRow)
	}
	code := noted.Tab(false)
	list := code.Tab(false)
	if list.row != listRow {
		t.Fatalf("tab back list row %d", list.row)
	}
	down := list.Move(1)
	if down.row != listRow+1 || down.fileTitle() != "OrderService.java" {
		t.Fatalf("list down %d %s", down.row, down.fileTitle())
	}
	back := down.CycleCategory(-1).CycleCategory(1)
	if back.risksOpen {
		t.Fatal("category cycle left risks open")
	}
	for i, f := range back.files {
		if f.id == back.fileID && back.row != i {
			t.Fatalf("zachowanie row %d want %d", back.row, i)
		}
	}
}

func TestReviewScreenNewFileScrollMovesWithCodeFocus(t *testing.T) {
	g, blobs := walk.DemoReview()
	m := NewReview(g, blobs)
	for m.fileTitle() != "OrderService.java" {
		m = m.Move(1)
	}
	before := visibleCodeLine(m)
	m = m.Tab(false)
	if m.focus != focusCode {
		m = m.Tab(false)
	}
	scroll0 := m.scroll[m.fileID]
	scrolled := m.Move(1)
	if scrolled.scroll[m.fileID] == scroll0 {
		t.Fatalf("scroll stuck at %d", scroll0)
	}
	after := visibleCodeLine(scrolled)
	if after == before && before != "" {
		t.Fatalf("visible line unchanged %q", after)
	}
}

func TestReviewScreenRenderFitsHeight(t *testing.T) {
	g, blobs := walk.DemoReview()
	for _, spec := range []struct {
		w, h int
	}{
		{70, 24},
		{100, 30},
		{120, 36},
	} {
		m := NewReview(g, blobs).Resize(spec.w, spec.h)
		lines := strings.Split(strings.TrimRight(m.Render(), "\n"), "\n")
		if len(lines) > spec.h {
			t.Fatalf("width %d height %d got %d lines", spec.w, spec.h, len(lines))
		}
	}
}

func TestReviewScreenRyzykaCategoryAppliesNoteImmediately(t *testing.T) {
	g, blobs := walk.DemoReview()
	m := NewReview(g, blobs)
	for m.category != "Ryzyka/Pytania" {
		m = m.CycleCategory(1)
	}
	if m.fileTitle() != "OrderService.java" || m.fileID != "f02" {
		t.Fatalf("file %s id %s", m.fileTitle(), m.fileID)
	}
	if !strings.Contains(m.sentence(), "OrderService.load") {
		t.Fatalf("sentence %q", m.sentence())
	}
}

func TestReviewScreenDecisionKeepsTheCode(t *testing.T) {
	g, blobs := walk.DemoReview()
	m := NewReview(g, blobs).WithDecision(FormInput{
		Ctx:       context.Background(),
		SessionID: "demo",
		ActorID:   "local-human",
		Target:    "ch",
		Snapshot:  g.Snapshot,
		Version:   1,
		Commands:  reviewFail{err: errors.New("engine save failed")},
	})
	opened, _ := m.Update(keyString("r"))
	m = opened.(ReviewScreen)
	body := m.Render()
	if !strings.Contains(body, "Demo") || !strings.Contains(body, "human_review") || !strings.Contains(body, "Save") || !strings.Contains(body, "int total") {
		t.Fatalf("open %s", body)
	}
	file := m.fileTitle()
	held, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m = held.(ReviewScreen)
	if m.fileTitle() != file || !strings.Contains(m.Render(), "int total") {
		t.Fatal("down left the code")
	}
	for i := 0; i < 2; i++ {
		next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
		m = next.(ReviewScreen)
	}
	for _, c := range "kept" {
		next, _ := m.Update(tea.KeyPressMsg{Code: c, Text: string(c)})
		m = next.(ReviewScreen)
	}
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m = next.(ReviewScreen)
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(ReviewScreen)
	if cmd == nil {
		t.Fatal("save did not submit")
	}
	next, _ = m.Update(EngineMsg{Err: errors.New("engine save failed")})
	m = next.(ReviewScreen)
	body = m.Render()
	if !strings.Contains(body, "engine save failed") || !strings.Contains(body, "kept") || !strings.Contains(body, "Save") || !strings.Contains(body, "int total") {
		t.Fatalf("error %s", body)
	}
	closed, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = closed.(ReviewScreen)
	body = m.Render()
	if strings.Contains(body, "engine save failed") || !strings.Contains(body, "int total") {
		t.Fatalf("esc %s", body)
	}
	moved, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	if moved.(ReviewScreen).fileTitle() == file {
		t.Fatal("down did not change the file after esc")
	}
}

type reviewFail struct{ err error }

func (f reviewFail) RecordDecision(context.Context, engine.DecisionCommand, engine.Actor) (engine.CommandResult, error) {
	return engine.CommandResult{}, f.err
}
func (reviewFail) RecordFeedback(context.Context, engine.FeedbackCommand, engine.Actor) (engine.CommandResult, error) {
	return engine.CommandResult{}, nil
}
func (reviewFail) RequestAnalysis(context.Context, engine.RequestAnalysisCommand) (engine.JobRef, error) {
	return engine.JobRef{}, nil
}
func (reviewFail) LoadSession(context.Context, engine.SessionID) (engine.SessionAggregate, error) {
	return engine.SessionAggregate{}, nil
}

func keyString(s string) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: rune(s[0]), Text: s}
}

func visibleCodeLine(m ReviewScreen) string {
	lines := m.aligned()
	i := m.scroll[m.fileID]
	if i < 0 || i >= len(lines) {
		return ""
	}
	return lines[i].After + lines[i].Before
}

func rowHasTotal(m ReviewScreen) bool {
	lines := m.aligned()
	i := m.scroll[m.fileID]
	if i < 0 || i >= len(lines) {
		return false
	}
	return strings.Contains(lines[i].Before+lines[i].After, "int total")
}
