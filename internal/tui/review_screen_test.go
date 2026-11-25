package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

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
	empty := NewReview(g, blobs).CycleCategory(1).Render()
	if !strings.Contains(empty, "Architektura") || !strings.Contains(empty, "dotyczy") {
		t.Fatalf("empty %s", empty)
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
	if !strings.Contains(body, "int total") && !strings.Contains(body, "!") {
		t.Fatalf("code sides missing %s", body)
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
	next, _ = m.Update(keyString("["))
	m = next.(ReviewScreen)
	if m.category != "Cel" {
		t.Fatalf("category %s", m.category)
	}
	narrow := m.Resize(70, 24)
	if strings.Count(narrow.Render(), "int total") == 0 {
		t.Fatal("narrow view dropped the code")
	}
	side, _ := narrow.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	side, _ = side.(ReviewScreen).Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	shown := side.(ReviewScreen)
	if shown.showAfter {
		t.Fatal("left on the code did not show the before side")
	}
}

func keyString(s string) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: rune(s[0]), Text: s}
}

func rowHasTotal(m ReviewScreen) bool {
	lines := m.aligned()
	i := m.scroll[m.fileID]
	if i < 0 || i >= len(lines) {
		return false
	}
	return strings.Contains(lines[i].Before+lines[i].After, "int total")
}