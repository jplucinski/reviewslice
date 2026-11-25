package tui

import (
	"strings"
	"testing"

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

func rowHasTotal(m ReviewScreen) bool {
	lines := m.aligned()
	i := m.scroll[m.fileID]
	if i < 0 || i >= len(lines) {
		return false
	}
	return strings.Contains(lines[i].Before+lines[i].After, "int total")
}