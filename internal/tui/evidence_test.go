package tui_test

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/presentation"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/tui"
)

func TestEvidenceView(t *testing.T) {
	t.Run("snapshot", func(t *testing.T) {
		src := &fixedEvidence{view: sampleEvidence()}
		view := openEvidence(t, src)
		view = view.Checkout("feature")
		screen := view.Render()
		if !strings.Contains(screen, "zażółć") || !strings.Contains(screen, "head body") {
			t.Fatalf("text lost after checkout:\n%s", screen)
		}
		if !strings.Contains(screen, "base-sha") || !strings.Contains(screen, "head-sha") {
			t.Fatalf("sha missing after checkout:\n%s", screen)
		}
		if src.calls != 1 {
			t.Fatalf("checkout refetched evidence %d", src.calls)
		}
	})

	t.Run("readable", func(t *testing.T) {
		view := openEvidence(t, &fixedEvidence{view: sampleEvidence()})
		body := view.Text()
		if !strings.Contains(body, "zażółć") || !strings.Contains(body, "\r\n") || !strings.Contains(body, strings.Repeat("x", 80)) {
			t.Fatalf("unreadable source:\n%s", body)
		}
	})

	t.Run("labels", func(t *testing.T) {
		cases := []struct {
			outcome review.EvidenceOutcome
			label   string
		}{
			{review.OutcomePassed, "zaliczony"},
			{review.OutcomeFailed, "niezaliczony"},
			{review.OutcomeNotRun, "nieuruchomiony"},
			{review.OutcomeStale, "nieaktualny"},
		}
		for _, tc := range cases {
			ev := sampleEvidence()
			ev.Outcome = tc.outcome
			view := openEvidence(t, &fixedEvidence{view: ev})
			if !strings.Contains(view.Render(), tc.label) || !strings.Contains(view.Render(), string(tc.outcome)) {
				t.Fatalf("%s render:\n%s", tc.outcome, view.Render())
			}
		}
	})

	t.Run("scroll", func(t *testing.T) {
		view := openEvidence(t, &fixedEvidence{view: sampleEvidence()})
		path := pathJoin(view.Path())
		focus := view.Focus()
		view = evKey(t, view, tea.KeyDown)
		if view.Line() != 1 {
			t.Fatalf("line %d", view.Line())
		}
		view = evKey(t, view, tea.KeyRight)
		if view.Column() != 4 {
			t.Fatalf("column %d", view.Column())
		}
		view = evKey(t, view, tea.KeyPgDown)
		if view.Line() != 1+view.Page() {
			t.Fatalf("page line %d page %d", view.Line(), view.Page())
		}
		if pathJoin(view.Path()) != path || view.Focus() != focus {
			t.Fatalf("scroll moved graph path %s focus %s", pathJoin(view.Path()), view.Focus())
		}
		_, cmd := view.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		if cmd != nil || pathJoin(view.Path()) != path {
			t.Fatal("enter in the viewer changed navigation")
		}
	})

	t.Run("mode", func(t *testing.T) {
		ev := sampleEvidence()
		ev.Before = nil
		view := openEvidence(t, &fixedEvidence{view: ev})
		if view.Mode() != "HEAD" {
			t.Fatalf("mode %s", view.Mode())
		}
		view = evText(t, view, "v")
		if view.Mode() != "DIFF" || !strings.Contains(view.Text(), "only diff") {
			t.Fatalf("mode %s text %s", view.Mode(), view.Text())
		}
		view = evText(t, view, "v")
		if view.Mode() != "HEAD" {
			t.Fatalf("wrapped to %s", view.Mode())
		}
	})

	t.Run("ansi", func(t *testing.T) {
		view := openEvidence(t, &fixedEvidence{view: sampleEvidence()})
		if strings.Contains(view.Text(), "\x1b") || strings.Contains(view.Render(), "\x1b") {
			t.Fatal("source escape remained")
		}
		if !strings.Contains(view.Text(), "zażółć") || !strings.Contains(view.Text(), "red") {
			t.Fatalf("visible text dropped:\n%s", view.Text())
		}
	})

	t.Run("return", func(t *testing.T) {
		view := openEvidence(t, &fixedEvidence{view: sampleEvidence()})
		view = evKey(t, view, tea.KeyDown)
		line := view.Line()
		view = evKey(t, view, tea.KeyEscape)
		if !view.Returned() || view.Line() != line {
			t.Fatalf("returned %v line %d", view.Returned(), view.Line())
		}
	})
}

func sampleEvidence() presentation.EvidenceView {
	snap := review.SnapshotRef{RepoID: "acme/payments", BaseSHA: "base-sha", HeadSHA: "head-sha"}
	base := "\x1b[31mred zażółć\x1b[0m\r\n" + strings.Repeat("x", 80) + "\r\n" + strings.Repeat("line\n", 12)
	return presentation.EvidenceView{
		ID: "ev-pay",
		Before: &presentation.EvidenceSide{
			Snapshot: snap, Side: review.SideBase, Path: "Pay.java", ContentHash: "hash-base", Text: base,
		},
		After: &presentation.EvidenceSide{
			Snapshot: snap, Side: review.SideHead, Path: "Pay.java", ContentHash: "hash-head",
			Text: "\x1b]0;title\ahead body\r\n" + strings.Repeat("y\n", 12),
		},
		Diff:    "only diff",
		Outcome: review.OutcomePassed,
	}
}

func openEvidence(t *testing.T, src tui.EvidenceAPI) tui.EvidenceViewer {
	t.Helper()
	view := tui.NewEvidence(engine.SessionID("sess"), "ev-pay", src).WithLocation([]review.NodeID{"pay", "ev-pay"}, "ev-pay")
	cmd := view.Load()
	if cmd == nil {
		t.Fatal("load produced no command")
	}
	next, loadCmd := view.Update(cmd())
	if loadCmd != nil {
		t.Fatal("loaded evidence issued another command")
	}
	return next
}

func evKey(t *testing.T, view tui.EvidenceViewer, code rune) tui.EvidenceViewer {
	t.Helper()
	next, cmd := view.Update(tea.KeyPressMsg{Code: code})
	if cmd != nil {
		t.Fatal("viewer key issued a command")
	}
	return next
}

func evText(t *testing.T, view tui.EvidenceViewer, text string) tui.EvidenceViewer {
	t.Helper()
	next, cmd := view.Update(tea.KeyPressMsg{Code: rune(text[0]), Text: text})
	if cmd != nil {
		t.Fatal("viewer key issued a command")
	}
	return next
}

func pathJoin(ids []review.NodeID) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = string(id)
	}
	return strings.Join(parts, "/")
}

type fixedEvidence struct {
	view  presentation.EvidenceView
	calls int
}

func (f *fixedEvidence) GetEvidence(context.Context, engine.SessionID, review.EvidenceID) (presentation.EvidenceView, error) {
	f.calls++
	return f.view, nil
}
