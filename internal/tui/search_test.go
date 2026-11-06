package tui_test

import (
	"context"
	"errors"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/tui"
)

func TestSearch(t *testing.T) {
	TestT44Stage1(t)
}

func TestT44Stage1(t *testing.T) {
	hits := []tui.QueryHit{
		{ID: "pay", Title: "Payment service", Symbol: "pay.Charge", Provenance: review.StatusFact},
		{ID: "queue", Title: "Queue wait", Symbol: "job.Queue", Provenance: review.StatusUnknown},
		{ID: "partial", Title: "Partial path", Symbol: "path.Part", Provenance: review.StatusHypothesis},
	}
	anchor := tui.ViewAnchor{FocusID: "col", Scroll: 8, Selected: 2, Path: []string{"root"}}

	t.Run("search_typing_cursor_and_results", func(t *testing.T) {
		q := tui.OpenSearch(anchor, hits)
		for _, ch := range []string{"q", "r", "w", "a", "b", "x", "?", ":", "/", "[", "]"} {
			q = driveQuery(t, q, letter(ch))
		}
		if q.Text() != "qrwabx?:/[]" || !q.Open() || q.History() != 0 {
			t.Fatalf("text %q open %v history %d", q.Text(), q.Open(), q.History())
		}
		if q.Place().FocusID != "col" || q.Place().Scroll != 8 || len(q.Place().Path) != 1 {
			t.Fatalf("typing moved the view %+v", q.Place())
		}

		q = driveQuery(t, q, press(tea.KeyLeft), press(tea.KeyHome), press(tea.KeyEnd), press(tea.KeyBackspace))
		if q.Text() != "qrwabx?:/[" || q.Cursor() != len([]rune(q.Text())) {
			t.Fatalf("backspace text %q cursor %d", q.Text(), q.Cursor())
		}
		q = driveQuery(t, q, press(tea.KeyHome), press(tea.KeyDelete))
		if q.Text() != "rwabx?:/[" || q.Cursor() != 0 {
			t.Fatalf("delete text %q cursor %d", q.Text(), q.Cursor())
		}

		pasted := driveQuery(t, tui.OpenSearch(anchor, hits), tea.PasteMsg{Content: "q:rwa/bx?[]"})
		if pasted.Text() != "q:rwa/bx?[]" || pasted.History() != 0 || pasted.Place().Scroll != 8 {
			t.Fatalf("paste %q history %d", pasted.Text(), pasted.History())
		}

		found := driveQuery(t, tui.OpenSearch(anchor, hits), letter("q"), letter("u"), letter("e"), letter("u"), letter("e"))
		got := found.Results()
		if len(got) != 1 || got[0].ID != "queue" || got[0].Provenance != review.StatusUnknown {
			t.Fatalf("symbol/title results %+v", got)
		}
		found = driveQuery(t, found, press(tea.KeyDown), press(tea.KeyUp))
		if found.Selected() != 0 {
			t.Fatalf("single result cursor %d", found.Selected())
		}
		opened := driveQuery(t, found, press(tea.KeyEnter))
		hit, ok := opened.Opened()
		place := opened.Place()
		if opened.Open() || !ok || hit.Provenance != review.StatusUnknown || opened.History() != 1 {
			t.Fatalf("open %+v history %d", hit, opened.History())
		}
		if place.FocusID != "queue" || place.Scroll != 0 || len(place.Path) != 2 || place.Path[1] != "queue" {
			t.Fatalf("jump %+v", place)
		}

		choose := driveQuery(t, tui.OpenSearch(anchor, hits), letter("p"))
		results := choose.Results()
		if len(results) != 2 || results[0].ID != "pay" || results[1].ID != "partial" {
			t.Fatalf("results %+v", results)
		}
		choose = driveQuery(t, choose, press(tea.KeyUp), press(tea.KeyDown))
		if choose.Selected() != 1 {
			t.Fatalf("selected %d", choose.Selected())
		}
		choose = driveQuery(t, choose, press(tea.KeyEnter))
		chosen, ok := choose.Opened()
		if !ok || chosen.ID != "partial" || chosen.Provenance != review.StatusHypothesis || choose.History() != 1 {
			t.Fatalf("chosen %+v history %d", chosen, choose.History())
		}

		empty := driveQuery(t, tui.OpenSearch(anchor, hits), press(tea.KeyEnter))
		if !empty.Open() || empty.Notice() != "Brak wyników" || empty.History() != 0 || empty.Place().FocusID != "col" {
			t.Fatalf("empty enter notice %q open %v", empty.Notice(), empty.Open())
		}
		miss := driveQuery(t, tui.OpenSearch(anchor, hits), letter("z"), letter("z"), letter("z"), press(tea.KeyEnter))
		if !miss.Open() || miss.Notice() != "Brak wyników" || miss.History() != 0 || miss.Place().Scroll != 8 {
			t.Fatalf("miss notice %q place %+v", miss.Notice(), miss.Place())
		}

		closed := driveQuery(t, tui.OpenSearch(anchor, hits), letter("p"), letter("a"), letter("y"), press(tea.KeyEsc))
		back := closed.Place()
		if closed.Open() || closed.History() != 0 || back.FocusID != "col" || back.Scroll != 8 || back.Selected != 2 || len(back.Path) != 1 || back.Path[0] != "root" {
			t.Fatalf("esc %+v history %d open %v", back, closed.History(), closed.Open())
		}
	})

	t.Run("palette_typing_cursor_and_results", func(t *testing.T) {
		q := tui.OpenPalette(anchor, hits)
		q = driveQuery(t, q, letter("q"), letter("r"), letter("?"), letter(":"))
		if q.Text() != "qr?:" || q.History() != 0 || q.Place().Scroll != 8 {
			t.Fatalf("palette text %q", q.Text())
		}
		q = driveQuery(t, q, press(tea.KeyLeft), press(tea.KeyRight), press(tea.KeyHome), press(tea.KeyEnd))
		if q.Cursor() != len([]rune(q.Text())) {
			t.Fatalf("palette cursor %d", q.Cursor())
		}
		q = driveQuery(t, tui.OpenPalette(anchor, hits), letter("p"), letter("a"), letter("y"))
		if len(q.Results()) != 1 || q.Results()[0].ID != "pay" {
			t.Fatalf("palette results %+v text %q", q.Results(), q.Text())
		}
		q = driveQuery(t, q, press(tea.KeyDown), press(tea.KeyEnter))
		opened, ok := q.Opened()
		place := q.Place()
		if !ok || opened.ID != "pay" || q.History() != 0 || place.FocusID != "col" || place.Scroll != 8 || len(place.Path) != 1 {
			t.Fatalf("palette enter %+v place %+v", opened, place)
		}
		again := driveQuery(t, tui.OpenPalette(anchor, hits), letter("x"), press(tea.KeyEsc))
		if again.Open() || again.Place().Selected != 2 || again.Place().Path[0] != "root" {
			t.Fatalf("palette esc %+v", again.Place())
		}
	})

	t.Run("filters_apply_and_cancel_keep_coverage", func(t *testing.T) {
		cov := engine.CoverageReport{
			Denominator:         7,
			Satisfied:           2,
			Partial:             1,
			Missing:             1,
			Stale:               1,
			Waived:              2,
			StrictCoverageLabel: "28%",
		}
		decisions := []string{"dec-1", "dec-2"}
		rows := []tui.FilterRow{
			{ID: "a", Title: "Goal known", Option: "goal"},
			{ID: "b", Title: "Goal unknown", Option: "goal", Unknown: true},
			{ID: "c", Title: "Behavior", Option: "behavior"},
			{ID: "d", Title: "Runtime unknown", Option: "runtime", Unknown: true},
		}
		list := tui.ViewAnchor{FocusID: "column-1", Scroll: 5, Selected: 1}
		panel := tui.OpenFilters(list, cov, decisions, rows)
		if len(panel.Shown()) != 4 || panel.Coverage().Denominator != 7 {
			t.Fatalf("open shown %d denominator %d", len(panel.Shown()), panel.Coverage().Denominator)
		}

		panel = driveFilter(t, panel, press(tea.KeySpace))
		if !panel.DraftHidesUnknown() || len(panel.Shown()) != 4 {
			t.Fatal("checkbox applied before Zastosuj")
		}
		panel = driveFilter(t, panel, press(tea.KeyTab), press(tea.KeyDown))
		if panel.FocusLabel() != "Opcja" || len(panel.Shown()) != 4 {
			t.Fatalf("option focus %s shown %d", panel.FocusLabel(), len(panel.Shown()))
		}
		panel = driveFilter(t, panel, press(tea.KeyTab))
		if panel.FocusLabel() != "Zastosuj" {
			t.Fatalf("apply focus %s", panel.FocusLabel())
		}
		panel = driveFilter(t, panel, press(tea.KeyEnter))
		shown := idsOf(panel.Shown())
		if panel.Open() || shown != "a" || panel.AppliedOption() != "goal" {
			t.Fatalf("applied open %v shown %s option %s", panel.Open(), shown, panel.AppliedOption())
		}
		assertCoverage(t, panel, decisions, list)

		panel = panel.Reopen()
		panel = driveFilter(t, panel, press(tea.KeyTab), press(tea.KeyDown), press(tea.KeyEsc))
		if panel.Open() || idsOf(panel.Shown()) != "a" || panel.AppliedOption() != "goal" {
			t.Fatalf("cancel shown %s option %s", idsOf(panel.Shown()), panel.AppliedOption())
		}
		assertCoverage(t, panel, decisions, list)

		panel = panel.Reopen()
		panel = driveFilter(t, panel, press(tea.KeyTab), press(tea.KeyTab), press(tea.KeyTab), press(tea.KeyEnter))
		if !panel.Open() || panel.FocusLabel() != "Wyczyść" || idsOf(panel.Shown()) != "abcd" {
			t.Fatalf("clear focus %s shown %s open %v", panel.FocusLabel(), idsOf(panel.Shown()), panel.Open())
		}
		assertCoverage(t, panel, decisions, list)

		panel = driveFilter(t, panel, press(tea.KeyTab), press(tea.KeySpace))
		panel = driveFilter(t, panel, press(tea.KeyTab), press(tea.KeyDown), press(tea.KeyDown), press(tea.KeyDown))
		panel = driveFilter(t, panel, press(tea.KeyTab), press(tea.KeyEnter))
		if panel.Open() || len(panel.Shown()) != 0 || panel.Place().FocusID != "column-1" || panel.Place().Scroll != 5 {
			t.Fatalf("empty list %+v shown %d", panel.Place(), len(panel.Shown()))
		}
		assertCoverage(t, panel, decisions, list)
		reopened := panel.Reopen()
		if !reopened.Open() || reopened.FocusLabel() != "Ukryj unknown" || len(reopened.Shown()) != 0 {
			t.Fatal("empty list could not reopen filters")
		}
	})
}

func TestT44Stage2(t *testing.T) {
	anchor := tui.ViewAnchor{FocusID: "col", Scroll: 4, Selected: 1, Path: []string{"root"}}
	disabled := tui.ActionAvailability{Disabled: map[tui.ActionID]string{tui.ActionReviewOpen: "brak targetu"}}

	t.Run("palette_reads_registry_help_and_disabled", func(t *testing.T) {
		colon := tui.OpenCommandPalette(anchor, disabled)
		bar, ok := tui.OpenPaletteFromBar(anchor, 0, disabled)
		if !ok || hitIDs(colon.Results()) != hitIDs(bar.Results()) {
			t.Fatalf("bar catalog %s colon %s", hitIDs(bar.Results()), hitIDs(colon.Results()))
		}
		if colon.Place().FocusID != "col" || colon.Place().Scroll != 4 {
			t.Fatalf("palette moved the view %+v", colon.Place())
		}

		commands := driveQuery(t, tui.OpenCommandPalette(anchor, disabled), letter("c"), letter("o"), letter("m"), letter("m"), letter("a"), letter("n"), letter("d"), letter("s"))
		found := commands.Results()
		if len(found) != 1 || found[0].Action != tui.ActionPaletteOpen || found[0].Help != "Polecenia" || found[0].Shortcut != ":" {
			t.Fatalf("synonym results %+v", found)
		}
		opened := driveQuery(t, commands, press(tea.KeyEnter))
		hit, ok := opened.Opened()
		if opened.Open() || !ok || hit.ID != string(tui.ActionPaletteOpen) || opened.History() != 0 || opened.Place().Scroll != 4 {
			t.Fatalf("palette choice %+v history %d", hit, opened.History())
		}

		palette := tui.OpenCommandPalette(anchor, disabled)
		reviewHit, ok := findHit(palette.Results(), string(tui.ActionReviewOpen))
		if !ok || reviewHit.Help != "Decyzja" || reviewHit.Shortcut != "r" || reviewHit.Reason != "brak targetu" {
			t.Fatalf("review row %+v", reviewHit)
		}
		cancelHit, ok := findHit(palette.Results(), string(tui.ActionJobCancelOpen))
		if !ok || cancelHit.Help != "Anuluj zadanie" || cancelHit.Shortcut != "x" || cancelHit.Reason != "" {
			t.Fatalf("cancel row %+v", cancelHit)
		}
		blocked := selectHit(t, palette, string(tui.ActionReviewOpen))
		blocked = driveQuery(t, blocked, press(tea.KeyEnter))
		if !blocked.Open() || blocked.Notice() != "brak targetu" {
			_, openedOK := blocked.Opened()
			t.Fatalf("disabled notice %q opened %v", blocked.Notice(), openedOK)
		}

		byCancel := driveQuery(t, tui.OpenCommandPalette(anchor, disabled), letter("c"), letter("a"), letter("n"), letter("c"), letter("e"), letter("l"))
		if len(byCancel.Results()) != 1 || byCancel.Results()[0].Action != tui.ActionJobCancelOpen {
			t.Fatalf("cancel synonym %+v", byCancel.Results())
		}
	})

	t.Run("job_select_confirm_and_status", func(t *testing.T) {
		jobs := []engine.Job{
			{ID: "queued", State: engine.JobQueued},
			{ID: "running", State: engine.JobRunning},
			{ID: "validating", State: engine.JobValidating},
			{ID: "wait", State: engine.JobRetryWait},
			{ID: "failed", State: engine.JobFailed},
			{ID: "interrupted", State: engine.JobInterrupted},
			{ID: "cancel", State: engine.JobCancelled},
			{ID: "done", State: engine.JobSucceeded},
		}
		want := map[engine.JobID]string{
			"queued": "queued", "running": "running", "validating": "running",
			"wait": "wait", "failed": "error", "interrupted": "error", "cancel": "cancel",
		}
		list := tui.OpenJobCancel(jobs, "", recordingCanceller{})
		for _, row := range list.Rows() {
			if row.Label != want[row.ID] && row.ID != "done" {
				t.Fatalf("label %s for %s", row.Label, row.ID)
			}
			if row.ID == "done" && (row.Label != "succeeded" || row.Active) {
				t.Fatalf("succeeded row %+v", row)
			}
		}
		if !list.Listing() || list.Confirming() || len(list.Cancelled()) != 0 {
			t.Fatal("opening the list cancelled a job")
		}

		picked, cmd := list.Update(letter("x"))
		if cmd != nil || !picked.Confirming() || picked.ConfirmLabel() != "Nie" || picked.Pending() != "queued" || len(picked.Cancelled()) != 0 {
			t.Fatalf("x confirm %q pending %s cancelled %v cmd %v", picked.ConfirmLabel(), picked.Pending(), picked.Cancelled(), cmd != nil)
		}
		declined, cmd := picked.Update(press(tea.KeyEnter))
		if cmd != nil || declined.Confirming() || !declined.Listing() || len(declined.Cancelled()) != 0 {
			t.Fatal("Nie cancelled a job")
		}

		idle := driveJobKeys(t, declined, press(tea.KeyDown), press(tea.KeyDown), press(tea.KeyDown), press(tea.KeyDown))
		refused, cmd := idle.Update(press(tea.KeyEnter))
		if cmd != nil || refused.Notice() != "zadanie nieaktywne" || len(refused.Cancelled()) != 0 {
			t.Fatalf("inactive notice %q cancelled %v", refused.Notice(), refused.Cancelled())
		}

		direct := tui.OpenJobCancel(jobs, "running", recordingCanceller{})
		if !direct.Confirming() || direct.ConfirmLabel() != "Nie" || direct.Pending() != "running" || direct.Listing() {
			t.Fatalf("direct confirm %q pending %s", direct.ConfirmLabel(), direct.Pending())
		}
		left, cmd := direct.Update(press(tea.KeyEnter))
		if cmd != nil || left.Open() || len(left.Cancelled()) != 0 {
			t.Fatal("default Nie cancelled the selected job")
		}

		again := tui.OpenJobCancel(jobs, "running", &recordingCanceller{})
		moved, cmd := again.Update(press(tea.KeyRight))
		if cmd != nil || moved.ConfirmLabel() != "Tak" {
			t.Fatalf("confirm focus %q", moved.ConfirmLabel())
		}
		issued, cmd := moved.Update(press(tea.KeyEnter))
		if cmd == nil || len(issued.Cancelled()) != 0 || !issued.InFlight() {
			t.Fatal("Tak cancelled inside Update")
		}
		msg := cmd()
		status, ok := msg.(tui.JobStatusMsg)
		if !ok || status.Err != nil || status.ID != "running" || status.Status != "cancel" {
			t.Fatalf("status %+v", msg)
		}
		done, cmd := issued.Update(status)
		if cmd != nil || len(done.Cancelled()) != 1 || done.Cancelled()[0] != "running" {
			t.Fatalf("cancelled %+v", done.Cancelled())
		}
		for _, row := range done.Rows() {
			if row.ID == "running" && row.Label != "cancel" {
				t.Fatalf("running label %s", row.Label)
			}
			if row.ID != "running" && row.ID != "cancel" && row.Label == "cancel" {
				t.Fatalf("extra cancel %s", row.ID)
			}
		}

		untouched := tui.OpenJobCancel(jobs, "", recordingCanceller{})
		for _, msg := range []tea.Msg{letter("q"), letter("a"), press(tea.KeyEnter), pressMod(tea.KeyTab, tea.ModCtrl)} {
			next, quit := untouched.Update(msg)
			if len(next.Cancelled()) != 0 {
				t.Fatalf("key cancelled %+v", next.Cancelled())
			}
			untouched = next
			if quit != nil {
				if _, ok := quit().(tea.QuitMsg); !ok {
					t.Fatal("unexpected command")
				}
			}
		}
	})

	t.Run("long_cancel_does_not_block_input", func(t *testing.T) {
		jobs := []engine.Job{{ID: "slow", State: engine.JobRunning}, {ID: "other", State: engine.JobQueued}}
		gate := &gateCanceller{started: make(chan engine.JobID, 2), release: make(chan struct{})}
		action := tui.OpenJobCancel(jobs, "slow", gate)
		moved, cmd := action.Update(press(tea.KeyRight))
		issued, cmd := moved.Update(press(tea.KeyEnter))
		if cmd == nil {
			t.Fatal("missing cancel command")
		}
		select {
		case id := <-gate.started:
			t.Fatalf("cancel ran inside Update for %s", id)
		default:
		}

		finished := make(chan tea.Msg, 1)
		go func() {
			finished <- cmd()
		}()
		select {
		case id := <-gate.started:
			if id != "slow" {
				t.Fatalf("cancelled %s", id)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("cancel command did not start")
		}

		typed, extra := issued.Update(letter("x"))
		if extra != nil || len(typed.Cancelled()) != 0 {
			t.Fatal("input while the job runs cancelled another job")
		}
		close(gate.release)
		var status tea.Msg
		select {
		case status = <-finished:
		case <-time.After(2 * time.Second):
			t.Fatal("cancel command did not finish")
		}
		done, extra := typed.Update(status)
		if extra != nil || len(done.Cancelled()) != 1 || done.Cancelled()[0] != "slow" {
			t.Fatalf("cancelled %+v", done.Cancelled())
		}
		if gate.contexts == 0 {
			t.Fatal("cancel had no context")
		}
	})
}

type recordingCanceller struct {
	ids []engine.JobID
}

func (c recordingCanceller) CancelJob(ctx context.Context, id engine.JobID) error {
	if ctx == nil {
		return errors.New("nil context")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	c.ids = append(c.ids, id)
	return nil
}

type gateCanceller struct {
	started  chan engine.JobID
	release  chan struct{}
	contexts int
}

func (g *gateCanceller) CancelJob(ctx context.Context, id engine.JobID) error {
	if ctx == nil {
		return errors.New("nil context")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	g.contexts++
	g.started <- id
	<-g.release
	return nil
}

func selectHit(t *testing.T, q tui.QueryOverlay, id string) tui.QueryOverlay {
	t.Helper()
	for i := 0; i < len(q.Results())+1; i++ {
		results := q.Results()
		if q.Selected() >= 0 && q.Selected() < len(results) && results[q.Selected()].ID == id {
			return q
		}
		q = driveQuery(t, q, press(tea.KeyDown))
	}
	t.Fatalf("missing %s", id)
	return q
}

func findHit(hits []tui.QueryHit, id string) (tui.QueryHit, bool) {
	for _, hit := range hits {
		if hit.ID == id {
			return hit, true
		}
	}
	return tui.QueryHit{}, false
}

func hitIDs(hits []tui.QueryHit) string {
	out := ""
	for _, hit := range hits {
		out += hit.ID + "\n"
	}
	return out
}

func driveJobKeys(t *testing.T, j tui.JobAction, msgs ...tea.Msg) tui.JobAction {
	t.Helper()
	for _, msg := range msgs {
		next, cmd := j.Update(msg)
		if cmd != nil {
			t.Fatal("job list issued a command")
		}
		j = next
	}
	return j
}

func driveQuery(t *testing.T, q tui.QueryOverlay, msgs ...tea.Msg) tui.QueryOverlay {
	t.Helper()
	for _, msg := range msgs {
		next, cmd := q.Update(msg)
		if cmd != nil {
			t.Fatal("query issued a command")
		}
		q = next
	}
	return q
}

func driveFilter(t *testing.T, p tui.FilterPanel, msgs ...tea.Msg) tui.FilterPanel {
	t.Helper()
	for _, msg := range msgs {
		next, cmd := p.Update(msg)
		if cmd != nil {
			t.Fatal("filter issued a command")
		}
		p = next
	}
	return p
}

func idsOf(rows []tui.FilterRow) string {
	out := ""
	for _, row := range rows {
		out += row.ID
	}
	return out
}

func assertCoverage(t *testing.T, panel tui.FilterPanel, decisions []string, list tui.ViewAnchor) {
	t.Helper()
	cov := panel.Coverage()
	if cov.Denominator != 7 || cov.Satisfied != 2 || cov.Partial != 1 || cov.Missing != 1 || cov.Stale != 1 || cov.Waived != 2 || cov.StrictCoverageLabel != "28%" {
		t.Fatalf("coverage %+v", cov)
	}
	got := panel.Decisions()
	if len(got) != len(decisions) || got[0] != decisions[0] || got[1] != decisions[1] {
		t.Fatalf("decisions %+v", got)
	}
	place := panel.Place()
	if place.FocusID != list.FocusID || place.Scroll != list.Scroll || place.Selected != list.Selected {
		t.Fatalf("place %+v", place)
	}
}
