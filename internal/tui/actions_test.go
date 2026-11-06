package tui_test

import (
	"context"
	"errors"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/tui"
)

type ctxKey struct{}

type recordedDecision struct {
	cmd   engine.DecisionCommand
	actor engine.Actor
}

type recordedFeedback struct {
	cmd   engine.FeedbackCommand
	actor engine.Actor
}

type fakeCommands struct {
	ctx           context.Context
	decisions     []recordedDecision
	feedback      []recordedFeedback
	analysis      []engine.RequestAnalysisCommand
	session       engine.SessionAggregate
	failErr       error
	failN         int
	acceptVersion engine.Version
	loads         int
}

func (f *fakeCommands) RecordDecision(ctx context.Context, cmd engine.DecisionCommand, actor engine.Actor) (engine.CommandResult, error) {
	f.ctx = ctx
	f.decisions = append(f.decisions, recordedDecision{cmd: cmd, actor: actor})
	if f.failErr != nil && len(f.decisions) <= f.failN {
		return engine.CommandResult{}, f.failErr
	}
	ver := engine.Version(2)
	if f.acceptVersion != 0 && cmd.ExpectedVersion == f.acceptVersion {
		ver = f.acceptVersion
	}
	return engine.CommandResult{CommandID: cmd.CommandID, Version: ver}, nil
}

func (f *fakeCommands) LoadSession(ctx context.Context, id engine.SessionID) (engine.SessionAggregate, error) {
	f.ctx = ctx
	f.loads++
	if f.session.ID == "" {
		f.session.ID = id
	}
	return f.session, nil
}

func (f *fakeCommands) RecordFeedback(ctx context.Context, cmd engine.FeedbackCommand, actor engine.Actor) (engine.CommandResult, error) {
	f.ctx = ctx
	f.feedback = append(f.feedback, recordedFeedback{cmd: cmd, actor: actor})
	return engine.CommandResult{CommandID: cmd.CommandID, Version: 2}, nil
}

type liveWorker struct {
	cancelled bool
}

func (w *liveWorker) Running() bool { return !w.cancelled }

func (w *liveWorker) Cancel() { w.cancelled = true }

func (f *fakeCommands) RequestAnalysis(ctx context.Context, cmd engine.RequestAnalysisCommand) (engine.JobRef, error) {
	f.ctx = ctx
	f.analysis = append(f.analysis, cmd)
	return engine.JobRef{ID: "job-1"}, nil
}

func TestT42Stage1(t *testing.T) {
	snap := review.SnapshotRef{RepoID: "repo", BaseSHA: "base", HeadSHA: "head"}
	obligations := []review.RequirementID{"req-behavior", "req-runtime"}

	t.Run("shortcuts_open_a_form", func(t *testing.T) {
		ctx := context.WithValue(context.Background(), ctxKey{}, "t42")
		fake := &fakeCommands{}
		in := tui.FormInput{
			Ctx: ctx, Commands: fake, SessionID: "sess-1", ActorID: "alice",
			Target: "chg-1", Snapshot: snap, Version: 1, Obligations: obligations,
		}
		want := []struct {
			action tui.ActionID
			focus  string
			save   string
		}{
			{tui.ActionReviewOpen, "status.human_review", "Zapisz"},
			{tui.ActionWaiverOpen, "status.waived", "Zapisz"},
			{tui.ActionAnalysisOpen, "scope", "Uruchom"},
			{tui.ActionFeedbackOpen, "verdict.correct", "Zapisz"},
		}
		for _, tc := range want {
			form, err := tui.OpenForm(tc.action, in)
			if err != nil {
				t.Fatal(err)
			}
			if form.Action() != tc.action || form.Submitted() || form.Dirty() || form.FocusID() != tc.focus {
				t.Fatalf("%s focus %s dirty %v submitted %v", tc.action, form.FocusID(), form.Dirty(), form.Submitted())
			}
			if tc.action != tui.ActionAnalysisOpen && form.Text("target") != "chg-1" {
				t.Fatalf("%s target %q", tc.action, form.Text("target"))
			}
			save := tabTo(t, form, "save")
			if save.FocusLabel() != tc.save || save.Submitted() {
				t.Fatalf("%s button %s submitted %v", tc.action, save.FocusLabel(), save.Submitted())
			}
		}
		if len(fake.decisions)+len(fake.feedback)+len(fake.analysis) != 0 {
			t.Fatal("opening a form called the engine")
		}
		if _, err := tui.OpenForm(tui.ActionQuit, in); err == nil {
			t.Fatal("quit opened a form")
		}
		clean, err := tui.OpenForm(tui.ActionReviewOpen, in)
		if err != nil {
			t.Fatal(err)
		}
		closed, cmd := clean.Update(press(tea.KeyEsc))
		if cmd != nil || !closed.Closed() || closed.ConfirmLabel() != "" {
			t.Fatal("clean esc should close without a question")
		}
	})

	t.Run("typed_text_does_not_act", func(t *testing.T) {
		form := openStageForm(t, &fakeCommands{})
		form = tabTo(t, form, "rationale")
		form = typeText(t, form, "rwaqynb")
		pasted, cmd := form.Update(tea.PasteMsg{Content: "q:rwa/bx?[]"})
		if cmd != nil {
			t.Fatal("paste issued a command")
		}
		if pasted.Text("rationale") != "rwaqynb"+"q:rwa/bx?[]" || pasted.Action() != tui.ActionReviewOpen || pasted.Submitted() {
			t.Fatalf("text %q action %s", pasted.Text("rationale"), pasted.Action())
		}
		held, cmd := pasted.Update(pressMod('c', tea.ModCtrl))
		if cmd != nil || held.Closed() || held.Text("rationale") != pasted.Text("rationale") {
			t.Fatal("ctrl+c changed the form")
		}
		if held.ConfirmLabel() != "" {
			held, cmd = held.Update(press(tea.KeyEsc))
			if cmd != nil || held.Closed() || held.ConfirmLabel() != "" || held.Text("rationale") != pasted.Text("rationale") {
				t.Fatal("ctrl+c changed the form")
			}
		}
		button := tabTo(t, held, "save")
		idle, cmd := button.Update(letter("r"))
		if cmd != nil || idle.FocusID() != "save" || idle.Submitted() {
			t.Fatal("a letter on Zapisz submitted")
		}
	})

	t.Run("explicit_submit_and_rationale", func(t *testing.T) {
		ctx := context.WithValue(context.Background(), ctxKey{}, "t42")
		fake := &fakeCommands{}
		form, err := tui.OpenForm(tui.ActionReviewOpen, stageInput(ctx, fake))
		if err != nil {
			t.Fatal(err)
		}
		form = tabTo(t, form, "obligation.req-behavior")
		form, cmd := form.Update(press(tea.KeySpace))
		if cmd != nil || !form.On("obligation.req-behavior") || form.On("obligation.req-runtime") {
			t.Fatal("space did not toggle the obligation")
		}
		form = tabTo(t, form, "save")
		blocked, cmd := form.Update(press(tea.KeyEnter))
		if cmd != nil || blocked.Error() != "uzasadnienie jest wymagane" || blocked.FocusID() != "rationale" || blocked.Submitted() {
			t.Fatalf("empty rationale error %q focus %s", blocked.Error(), blocked.FocusID())
		}
		blocked = typeText(t, blocked, "because the obligation holds")
		newline, cmd := blocked.Update(press(tea.KeyEnter))
		if cmd != nil || newline.Text("rationale") != "because the obligation holds\n" || newline.FocusID() != "rationale" {
			t.Fatalf("rationale enter %q focus %s", newline.Text("rationale"), newline.FocusID())
		}
		form = tabTo(t, newline, "save")
		form, cmd = form.Update(press(tea.KeyEnter))
		if cmd == nil {
			t.Fatal("Zapisz did not submit")
		}
		again, cmd2 := form.Update(press(tea.KeyEnter))
		if cmd2 != nil || again.Text("rationale") != form.Text("rationale") {
			t.Fatal("second enter submitted again")
		}
		msg := cmd()
		got, ok := msg.(tui.EngineMsg)
		if !ok || got.Err != nil || got.Conflict || got.Version != 2 || got.CommandID == "" {
			t.Fatalf("result %+v", msg)
		}
		form, cmd = again.Update(got)
		if cmd != nil || !form.Submitted() || form.Text("rationale") != "because the obligation holds\n" {
			t.Fatal("success dropped the rationale")
		}
		if len(fake.decisions) != 1 || len(fake.feedback) != 0 || len(fake.analysis) != 0 {
			t.Fatalf("calls decision %d feedback %d analysis %d", len(fake.decisions), len(fake.feedback), len(fake.analysis))
		}
		dec := fake.decisions[0]
		if dec.actor.Kind != review.AuthorHuman || dec.actor.ID != "alice" {
			t.Fatalf("actor %+v", dec.actor)
		}
		if dec.cmd.Status != engine.DecisionHumanReview || dec.cmd.NodeID != "chg-1" || dec.cmd.ExpectedVersion != 1 {
			t.Fatalf("command %+v", dec.cmd)
		}
		if dec.cmd.Reason != "because the obligation holds\n" || len(dec.cmd.ObligationIDs) != 1 || dec.cmd.ObligationIDs[0] != "req-behavior" {
			t.Fatalf("reason %q obligations %+v", dec.cmd.Reason, dec.cmd.ObligationIDs)
		}
		if dec.cmd.Snapshot != snap || dec.cmd.CommandID != got.CommandID {
			t.Fatalf("snapshot %+v id %s", dec.cmd.Snapshot, dec.cmd.CommandID)
		}
		if fake.ctx.Value(ctxKey{}) != "t42" {
			t.Fatal("submit lost the context")
		}

		waiverFake := &fakeCommands{}
		waiver, err := tui.OpenForm(tui.ActionWaiverOpen, stageInput(ctx, waiverFake))
		if err != nil {
			t.Fatal(err)
		}
		waiver = typeText(t, tabTo(t, waiver, "rationale"), "out of scope for this release")
		waiver = tabTo(t, waiver, "save")
		waiver, cmd = waiver.Update(press(tea.KeyEnter))
		if cmd == nil {
			t.Fatal("waiver did not submit")
		}
		if _, ok := cmd().(tui.EngineMsg); !ok || len(waiverFake.decisions) != 1 || waiverFake.decisions[0].cmd.Status != engine.DecisionWaived {
			t.Fatalf("waiver %+v", waiverFake.decisions)
		}
		if waiverFake.decisions[0].actor.Kind != review.AuthorHuman {
			t.Fatal("waiver actor is not human")
		}

		analysisFake := &fakeCommands{}
		analysis, err := tui.OpenForm(tui.ActionAnalysisOpen, stageInput(ctx, analysisFake))
		if err != nil {
			t.Fatal(err)
		}
		empty := tabTo(t, analysis, "save")
		empty, cmd = empty.Update(press(tea.KeyEnter))
		if cmd != nil || empty.Error() != "zakres jest wymagany" || empty.FocusID() != "scope" {
			t.Fatalf("empty analysis error %q focus %s", empty.Error(), empty.FocusID())
		}
		analysis = typeText(t, empty, "behavior")
		moved, cmd := analysis.Update(press(tea.KeyEnter))
		if cmd != nil || moved.FocusID() != "model" || moved.Text("scope") != "behavior" {
			t.Fatalf("line enter focus %s text %q", moved.FocusID(), moved.Text("scope"))
		}
		moved = typeText(t, moved, "local")
		moved, _ = moved.Update(press(tea.KeyEnter))
		moved = typeText(t, moved, "1")
		run := tabTo(t, moved, "save")
		if run.FocusLabel() != "Uruchom" {
			t.Fatalf("button %s", run.FocusLabel())
		}
		run, cmd = run.Update(press(tea.KeyEnter))
		if cmd == nil {
			t.Fatal("Uruchom did not submit")
		}
		if _, ok := cmd().(tui.EngineMsg); !ok {
			t.Fatal("analysis result type")
		}
		if len(analysisFake.analysis) != 1 || analysisFake.analysis[0].AnalysisID != "behavior" || len(analysisFake.decisions) != 0 {
			t.Fatalf("analysis %+v", analysisFake.analysis)
		}
		if run.Text("model") != "local" || run.Text("cost") != "1" {
			t.Fatalf("model %q cost %q", run.Text("model"), run.Text("cost"))
		}

		feedbackFake := &fakeCommands{}
		feedback, err := tui.OpenForm(tui.ActionFeedbackOpen, stageInput(ctx, feedbackFake))
		if err != nil {
			t.Fatal(err)
		}
		feedback = tabTo(t, feedback, "verdict.incorrect")
		feedback, cmd = feedback.Update(press(tea.KeySpace))
		if cmd != nil || !feedback.On("verdict.incorrect") || feedback.On("verdict.correct") {
			t.Fatal("space did not select the verdict")
		}
		feedback = typeText(t, tabTo(t, feedback, "comment"), "missing edge")
		feedback, cmd = tabTo(t, feedback, "save").Update(press(tea.KeyEnter))
		if cmd == nil {
			t.Fatal("feedback did not submit")
		}
		if _, ok := cmd().(tui.EngineMsg); !ok || len(feedbackFake.feedback) != 1 {
			t.Fatal("feedback was not recorded")
		}
		fb := feedbackFake.feedback[0]
		if fb.cmd.Verdict != engine.FeedbackIncorrect || fb.cmd.Comment != "missing edge" || fb.actor.Kind != review.AuthorHuman || fb.actor.ID != "alice" {
			t.Fatalf("feedback %+v actor %+v", fb.cmd, fb.actor)
		}
	})

	t.Run("dirty_esc_asks_before_discard", func(t *testing.T) {
		form := typeText(t, tabTo(t, openStageForm(t, &fakeCommands{}), "rationale"), "keep me")
		asked, cmd := form.Update(press(tea.KeyEsc))
		if cmd != nil || asked.ConfirmLabel() != "Wróć" || asked.Text("rationale") != "keep me" {
			t.Fatalf("confirm %q", asked.ConfirmLabel())
		}
		lettered, cmd := asked.Update(letter("y"))
		if cmd != nil || lettered.ConfirmLabel() != "Wróć" || lettered.Text("rationale") != "keep me" || lettered.Closed() {
			t.Fatal("y discarded or submitted")
		}
		nope, cmd := lettered.Update(letter("n"))
		if cmd != nil || nope.ConfirmLabel() != "Wróć" || nope.Closed() {
			t.Fatal("n activated the confirm")
		}
		back, cmd := nope.Update(press(tea.KeyEsc))
		if cmd != nil || back.ConfirmLabel() != "" || back.Text("rationale") != "keep me" || back.Closed() {
			t.Fatal("esc dropped the rationale")
		}
		asked, _ = back.Update(press(tea.KeyEsc))
		discard := tabToConfirm(t, asked, "Odrzuć")
		closed, cmd := discard.Update(press(tea.KeyEnter))
		if cmd != nil || !closed.Closed() {
			t.Fatal("discard did not close")
		}
	})
}

func TestT42Stage2(t *testing.T) {
	reason := "because the obligation holds"
	fresh := review.SnapshotRef{RepoID: "repo", BaseSHA: "base", HeadSHA: "head-2"}

	t.Run("version_conflict_keeps_text_and_command", func(t *testing.T) {
		ctx := context.WithValue(context.Background(), ctxKey{}, "t42")
		fake := &fakeCommands{
			failErr:       engine.ErrVersionConflict,
			failN:         1,
			acceptVersion: 4,
			session: engine.SessionAggregate{
				ID:       "sess-1",
				Version:  4,
				Snapshot: fresh,
				Decisions: []engine.DecisionRecord{{
					NodeID: "chg-1",
					Status: engine.DecisionProposed,
					Actor:  engine.Actor{Kind: review.AuthorAgent, ID: "bot"},
					Reason: "model says ok",
				}},
			},
		}
		form, cmd := submitReview(t, ctx, fake, reason)
		id := form.CommandID()
		if id == "" {
			t.Fatal("submit did not keep a command id")
		}
		msg := cmd()
		got, ok := msg.(tui.EngineMsg)
		if !ok || !got.Conflict || got.Unknown || got.CommandID != id || got.Version != 4 || got.Snapshot != fresh || got.Err == nil || got.Err.Error() != "VERSION_CONFLICT" {
			t.Fatalf("conflict msg %+v", msg)
		}
		form, cmd = form.Update(got)
		if cmd != nil || len(fake.decisions) != 1 || fake.loads != 1 {
			t.Fatalf("silent retry calls %d loads %d", len(fake.decisions), fake.loads)
		}
		if form.Text("rationale") != reason || !form.On("obligation.req-behavior") || form.On("obligation.req-runtime") {
			t.Fatalf("content rationale %q behavior %v runtime %v", form.Text("rationale"), form.On("obligation.req-behavior"), form.On("obligation.req-runtime"))
		}
		if form.Text("snapshot") != "repo base..head-2" || form.Version() != 4 || !form.Conflict() || form.Unknown() || form.Submitted() || form.Error() != "VERSION_CONFLICT" {
			t.Fatalf("view snap %q version %d conflict %v submitted %v err %q", form.Text("snapshot"), form.Version(), form.Conflict(), form.Submitted(), form.Error())
		}
		if form.CommandID() != id || !form.On("status.human_review") || form.On("status.accepted_risk") {
			t.Fatalf("command %s status human %v", form.CommandID(), form.On("status.human_review"))
		}
		if fake.ctx.Value(ctxKey{}) != "t42" {
			t.Fatal("conflict refresh lost the context")
		}
		held := tabTo(t, form, "rationale")
		pasted, cmd := held.Update(tea.PasteMsg{Content: "rwa"})
		if cmd != nil || pasted.Text("rationale") != reason+"rwa" || len(fake.decisions) != 1 || pasted.CommandID() != id {
			t.Fatal("paste retried the decision")
		}
		newline, cmd := pasted.Update(press(tea.KeyEnter))
		if cmd != nil || newline.Text("rationale") != reason+"rwa\n" || len(fake.decisions) != 1 {
			t.Fatal("repeat enter retried the decision")
		}
		save := tabTo(t, newline, "save")
		save, cmd = save.Update(press(tea.KeyEnter))
		if cmd == nil {
			t.Fatal("conscious save did not submit")
		}
		again, cmd2 := save.Update(press(tea.KeyEnter))
		if cmd2 != nil || again.CommandID() != id {
			t.Fatal("repeat save minted a command")
		}
		msg = cmd()
		got, ok = msg.(tui.EngineMsg)
		if !ok || got.Err != nil || got.Conflict || got.CommandID != id || got.Version != 4 {
			t.Fatalf("replay %+v", msg)
		}
		if len(fake.decisions) != 2 || fake.decisions[1].cmd.CommandID != id || fake.decisions[0].cmd.CommandID != id {
			t.Fatalf("ids %+v", fake.decisions)
		}
		replay := fake.decisions[1]
		if replay.cmd.ExpectedVersion != 4 || replay.cmd.Snapshot != fresh || replay.cmd.Reason != reason+"rwa\n" || replay.actor.Kind != review.AuthorHuman {
			t.Fatalf("replay %+v actor %+v", replay.cmd, replay.actor)
		}
		if replay.cmd.Status != engine.DecisionHumanReview || len(replay.cmd.ObligationIDs) != 1 || replay.cmd.ObligationIDs[0] != "req-behavior" {
			t.Fatalf("replay choice %+v", replay.cmd)
		}
		if fake.loads != 1 {
			t.Fatalf("loads %d", fake.loads)
		}
	})

	t.Run("unknown_result_replays_same_command", func(t *testing.T) {
		ctx := context.WithValue(context.Background(), ctxKey{}, "t42")
		fake := &fakeCommands{failErr: errors.New("timeout"), failN: 1}
		form, cmd := submitReview(t, ctx, fake, reason)
		id := form.CommandID()
		msg := cmd()
		got, ok := msg.(tui.EngineMsg)
		if !ok || !got.Unknown || got.Conflict || got.CommandID != id || got.Err == nil || got.Err.Error() != "Wynik nieznany" {
			t.Fatalf("unknown msg %+v", msg)
		}
		form, cmd = form.Update(got)
		if cmd != nil || form.Error() != "Wynik nieznany" || !form.Unknown() || form.Submitted() || form.Conflict() || form.CommandID() != id {
			t.Fatalf("unknown state err %q id %s", form.Error(), form.CommandID())
		}
		if form.ConfirmLabel() != "Wyjdź i sprawdź po powrocie" || form.Text("rationale") != reason {
			t.Fatalf("confirm %q text %q", form.ConfirmLabel(), form.Text("rationale"))
		}
		stay, cmd := form.Update(press(tea.KeyEnter))
		if cmd != nil || stay.Closed() || stay.ConfirmLabel() != "Wyjdź i sprawdź po powrocie" || len(fake.decisions) != 1 || stay.CommandID() != id {
			t.Fatal("default confirm replayed or closed")
		}
		lettered, cmd := stay.Update(letter("n"))
		if cmd != nil || lettered.ConfirmLabel() != stay.ConfirmLabel() || lettered.Text("rationale") != reason {
			t.Fatal("n activated the unknown prompt")
		}
		pasted, cmd := lettered.Update(tea.PasteMsg{Content: "rwa"})
		if cmd != nil || pasted.Text("rationale") != reason || len(fake.decisions) != 1 {
			t.Fatal("paste changed the unconfirmed form")
		}
		check := tabToConfirm(t, pasted, "Sprawdź status")
		check, cmd = check.Update(press(tea.KeyEnter))
		if cmd == nil || check.CommandID() != id {
			t.Fatal("status check did not replay")
		}
		idle, cmd2 := check.Update(press(tea.KeyEnter))
		if cmd2 != nil || idle.CommandID() != id || len(fake.decisions) != 1 {
			t.Fatal("repeat status check minted a command")
		}
		msg = cmd()
		got, ok = msg.(tui.EngineMsg)
		if !ok || got.Err != nil || got.Unknown || got.CommandID != id {
			t.Fatalf("status %+v", msg)
		}
		if len(fake.decisions) != 2 || fake.decisions[0].cmd.CommandID != id || fake.decisions[1].cmd.CommandID != id {
			t.Fatalf("ids %+v", fake.decisions)
		}
		if fake.decisions[1].cmd.ExpectedVersion != 1 || fake.decisions[1].cmd.Reason != reason || fake.decisions[1].cmd.Snapshot != fake.decisions[0].cmd.Snapshot {
			t.Fatalf("replay %+v", fake.decisions[1].cmd)
		}
		if fake.loads != 0 {
			t.Fatal("unknown response refreshed the session")
		}
		form, cmd = idle.Update(got)
		if cmd != nil || !form.Submitted() || form.Unknown() || form.CommandID() != id || form.Text("rationale") != reason || form.ConfirmLabel() != "" {
			t.Fatal("status result dropped the rationale or the command id")
		}
	})

	t.Run("agent_result_does_not_submit_human_review", func(t *testing.T) {
		form := typeText(t, tabTo(t, openStageForm(t, &fakeCommands{}), "rationale"), reason)
		msg := tui.EngineMsg{
			CommandID: "agent-cmd",
			Version:   9,
			Actor:     engine.Actor{Kind: review.AuthorAgent, ID: "bot"},
		}
		got, cmd := form.Update(msg)
		if cmd != nil || got.Submitted() || got.Conflict() || got.CommandID() != "" || got.Version() != 1 {
			t.Fatalf("agent submit %v id %s version %d", got.Submitted(), got.CommandID(), got.Version())
		}
		if got.Text("rationale") != reason || !got.On("status.human_review") || got.On("status.accepted_risk") {
			t.Fatal("agent result changed the human form")
		}
	})
}

func TestT42Stage3(t *testing.T) {
	t.Run("esc_confirms_wroc", func(t *testing.T) {
		form := typeText(t, tabTo(t, openStageForm(t, &fakeCommands{}), "rationale"), "keep me")
		asked, cmd := form.Update(press(tea.KeyEsc))
		if cmd != nil || asked.Closed() || asked.ConfirmLabel() != "Wróć" || asked.ConfirmQuestion() != "Odrzucić zmiany?" || asked.Text("rationale") != "keep me" {
			t.Fatalf("esc confirm %q %q closed %v", asked.ConfirmQuestion(), asked.ConfirmLabel(), asked.Closed())
		}
		back, cmd := asked.Update(press(tea.KeyEsc))
		if cmd != nil || back.ConfirmLabel() != "" || back.Text("rationale") != "keep me" || back.Closed() {
			t.Fatal("esc from confirm dropped the rationale")
		}
	})

	t.Run("ctrl_c_confirms_wroc_and_second_keeps_it", func(t *testing.T) {
		worker := &liveWorker{}
		form := openWorkerForm(t, worker)
		form = typeText(t, tabTo(t, form, "rationale"), "keep me")
		asked, cmd := form.Update(pressMod('c', tea.ModCtrl))
		if cmd != nil || asked.Closed() || asked.ConfirmLabel() != "Wróć" || asked.ConfirmQuestion() != "Odrzucić zmiany i wyjść?" || asked.Text("rationale") != "keep me" {
			t.Fatalf("ctrl+c confirm %q %q", asked.ConfirmQuestion(), asked.ConfirmLabel())
		}
		again, cmd := asked.Update(pressMod('c', tea.ModCtrl))
		if cmd != nil || again.Closed() || again.ConfirmLabel() != "Wróć" || again.ConfirmQuestion() != "Odrzucić zmiany i wyjść?" || again.Text("rationale") != "keep me" {
			t.Fatal("second ctrl+c forced quit")
		}
		for _, key := range []string{"y", "n"} {
			lettered, cmd := again.Update(letter(key))
			if cmd != nil || lettered.ConfirmLabel() != "Wróć" || lettered.Closed() || lettered.Text("rationale") != "keep me" {
				t.Fatalf("%s activated the quit confirm", key)
			}
			again = lettered
		}
		back, cmd := again.Update(press(tea.KeyEsc))
		if cmd != nil || back.ConfirmLabel() != "" || back.Closed() || back.Text("rationale") != "keep me" {
			t.Fatal("esc from quit confirm dropped the rationale")
		}
		exit := tabToConfirm(t, asked, "Wyjdź")
		closed, cmd := exit.Update(press(tea.KeyEnter))
		if cmd == nil || !closed.Closed() {
			t.Fatal("Wyjdź did not close")
		}
		if _, ok := cmd().(tea.QuitMsg); !ok {
			t.Fatal("Wyjdź did not quit the TUI")
		}
		if !worker.Running() {
			t.Fatal("confirmed exit stopped the worker")
		}
	})

	t.Run("q_in_field_is_text", func(t *testing.T) {
		form := tabTo(t, openStageForm(t, &fakeCommands{}), "rationale")
		got, cmd := form.Update(letter("q"))
		if cmd != nil || got.Closed() || got.ConfirmLabel() != "" || got.Text("rationale") != "q" {
			t.Fatalf("field q text %q confirm %q", got.Text("rationale"), got.ConfirmLabel())
		}
	})

	t.Run("browse_q_leaves_worker", func(t *testing.T) {
		worker := &liveWorker{}
		cmd := tui.BrowseQuit(letter("q"), worker)
		if cmd == nil {
			t.Fatal("browse q did not quit")
		}
		if _, ok := cmd().(tea.QuitMsg); !ok {
			t.Fatal("browse q did not quit the TUI")
		}
		if !worker.Running() {
			t.Fatal("browse q stopped the worker")
		}
		cmd = tui.BrowseQuit(pressMod('c', tea.ModCtrl), worker)
		if cmd == nil {
			t.Fatal("browse ctrl+c did not quit")
		}
		if _, ok := cmd().(tea.QuitMsg); !ok || !worker.Running() {
			t.Fatal("browse ctrl+c stopped the worker")
		}
		if tui.BrowseQuit(letter("r"), worker) != nil {
			t.Fatal("browse r quit the TUI")
		}
	})

	t.Run("clean_ctrl_c_quits_without_cancelling_worker", func(t *testing.T) {
		worker := &liveWorker{}
		form := openWorkerForm(t, worker)
		got, cmd := form.Update(pressMod('c', tea.ModCtrl))
		if cmd == nil || got.Closed() || got.ConfirmLabel() != "" || got.Dirty() {
			t.Fatal("clean ctrl+c asked a question")
		}
		if _, ok := cmd().(tea.QuitMsg); !ok || !worker.Running() {
			t.Fatal("clean ctrl+c stopped the worker")
		}
	})

	t.Run("unknown_ctrl_c_keeps_status_choice", func(t *testing.T) {
		ctx := context.WithValue(context.Background(), ctxKey{}, "t42")
		fake := &fakeCommands{failErr: errors.New("timeout"), failN: 1}
		form, cmd := submitReview(t, ctx, fake, "because the obligation holds")
		id := form.CommandID()
		msg := cmd()
		got, ok := msg.(tui.EngineMsg)
		if !ok || !got.Unknown {
			t.Fatalf("unknown %+v", msg)
		}
		form, cmd = form.Update(got)
		held, cmd := form.Update(pressMod('c', tea.ModCtrl))
		if cmd != nil || held.Closed() || held.CommandID() != id || held.ConfirmLabel() != "Wyjdź i sprawdź po powrocie" || len(fake.decisions) != 1 {
			t.Fatalf("ctrl+c changed unknown confirm %q id %s calls %d", held.ConfirmLabel(), held.CommandID(), len(fake.decisions))
		}
	})
}

func TestDecisionAction(t *testing.T) {
	reason := "because the obligation holds"

	t.Run("letters_and_paste_stay_text", func(t *testing.T) {
		form := typeText(t, tabTo(t, openStageForm(t, &fakeCommands{}), "rationale"), "rwaqynb")
		pasted, cmd := form.Update(tea.PasteMsg{Content: "q:rwa/bx?[]"})
		if cmd != nil || pasted.Submitted() || pasted.Text("rationale") != "rwaqynb"+"q:rwa/bx?[]" {
			t.Fatalf("text %q", pasted.Text("rationale"))
		}
	})

	t.Run("esc_confirm_keeps_text", func(t *testing.T) {
		form := typeText(t, tabTo(t, openStageForm(t, &fakeCommands{}), "rationale"), "keep me")
		asked, cmd := form.Update(press(tea.KeyEsc))
		if cmd != nil || asked.ConfirmLabel() != "Wróć" || asked.Text("rationale") != "keep me" {
			t.Fatal("esc did not ask before discard")
		}
		back, cmd := asked.Update(press(tea.KeyEsc))
		if cmd != nil || back.ConfirmLabel() != "" || back.Closed() || back.Text("rationale") != "keep me" {
			t.Fatal("esc dropped the rationale")
		}
	})

	t.Run("ctrl_c_keeps_dirty_text", func(t *testing.T) {
		form := typeText(t, tabTo(t, openStageForm(t, &fakeCommands{}), "rationale"), "keep me")
		held, cmd := form.Update(pressMod('c', tea.ModCtrl))
		if cmd != nil || held.Closed() || held.Text("rationale") != "keep me" || held.ConfirmLabel() != "Wróć" {
			t.Fatal("ctrl+c lost the rationale")
		}
	})

	t.Run("repeated_submit_keeps_command_id", func(t *testing.T) {
		ctx := context.WithValue(context.Background(), ctxKey{}, "t42")
		fake := &fakeCommands{failErr: engine.ErrVersionConflict, failN: 1, acceptVersion: 4, session: engine.SessionAggregate{ID: "sess-1", Version: 4}}
		form, cmd := submitReview(t, ctx, fake, reason)
		id := form.CommandID()
		again, cmd2 := form.Update(press(tea.KeyEnter))
		if cmd2 != nil || again.CommandID() != id {
			t.Fatal("second enter minted a command")
		}
		msg := cmd().(tui.EngineMsg)
		if !msg.Conflict || msg.CommandID != id {
			t.Fatalf("conflict %+v", msg)
		}
		form, cmd = again.Update(msg)
		if cmd != nil || form.CommandID() != id || form.Text("rationale") != reason {
			t.Fatal("conflict dropped the command or the rationale")
		}
		form, cmd = tabTo(t, form, "save").Update(press(tea.KeyEnter))
		if cmd == nil || form.CommandID() != id {
			t.Fatal("resubmit minted a command")
		}
		msg = cmd().(tui.EngineMsg)
		if msg.Err != nil || msg.CommandID != id || len(fake.decisions) != 2 || fake.decisions[1].cmd.CommandID != id {
			t.Fatalf("replay %+v calls %d", msg, len(fake.decisions))
		}
	})

	t.Run("unknown_status_check_and_exit", func(t *testing.T) {
		ctx := context.WithValue(context.Background(), ctxKey{}, "t42")
		fake := &fakeCommands{failErr: errors.New("timeout"), failN: 1}
		form, cmd := submitReview(t, ctx, fake, reason)
		id := form.CommandID()
		msg := cmd().(tui.EngineMsg)
		if !msg.Unknown || msg.CommandID != id {
			t.Fatalf("unknown %+v", msg)
		}
		form, cmd = form.Update(msg)
		if cmd != nil || form.ConfirmLabel() != "Wyjdź i sprawdź po powrocie" || form.CommandID() != id {
			t.Fatalf("exit choice %q id %s", form.ConfirmLabel(), form.CommandID())
		}
		stay, cmd := form.Update(press(tea.KeyEnter))
		if cmd != nil || stay.Closed() || len(fake.decisions) != 1 || stay.CommandID() != id {
			t.Fatal("default unknown choice retried or closed")
		}
		check, cmd := tabToConfirm(t, stay, "Sprawdź status").Update(press(tea.KeyEnter))
		if cmd == nil || check.CommandID() != id {
			t.Fatal("status check minted a command")
		}
		msg = cmd().(tui.EngineMsg)
		if msg.Err != nil || msg.CommandID != id || len(fake.decisions) != 2 || fake.decisions[1].cmd.CommandID != id {
			t.Fatalf("status %+v", msg)
		}
	})
}

func submitReview(t *testing.T, ctx context.Context, fake *fakeCommands, reason string) (tui.Form, tea.Cmd) {
	t.Helper()
	form, err := tui.OpenForm(tui.ActionReviewOpen, stageInput(ctx, fake))
	if err != nil {
		t.Fatal(err)
	}
	form = tabTo(t, form, "obligation.req-behavior")
	form, cmd := form.Update(press(tea.KeySpace))
	if cmd != nil {
		t.Fatal("space issued a command")
	}
	form = typeText(t, tabTo(t, form, "rationale"), reason)
	form, cmd = tabTo(t, form, "save").Update(press(tea.KeyEnter))
	if cmd == nil {
		t.Fatal("Zapisz did not submit")
	}
	return form, cmd
}

func stageInput(ctx context.Context, commands tui.ReviewCommands) tui.FormInput {
	return tui.FormInput{
		Ctx: ctx, Commands: commands, SessionID: "sess-1", ActorID: "alice",
		Target: "chg-1", Snapshot: review.SnapshotRef{RepoID: "repo", BaseSHA: "base", HeadSHA: "head"},
		Version: 1, Obligations: []review.RequirementID{"req-behavior", "req-runtime"},
	}
}

func openWorkerForm(t *testing.T, worker tui.Worker) tui.Form {
	t.Helper()
	in := stageInput(context.Background(), &fakeCommands{})
	in.Worker = worker
	form, err := tui.OpenForm(tui.ActionReviewOpen, in)
	if err != nil {
		t.Fatal(err)
	}
	return form
}

func openStageForm(t *testing.T, commands tui.ReviewCommands) tui.Form {
	t.Helper()
	form, err := tui.OpenForm(tui.ActionReviewOpen, stageInput(context.Background(), commands))
	if err != nil {
		t.Fatal(err)
	}
	return form
}

func tabTo(t *testing.T, form tui.Form, id string) tui.Form {
	t.Helper()
	for i := 0; i < 24; i++ {
		if form.FocusID() == id {
			return form
		}
		var cmd tea.Cmd
		form, cmd = form.Update(press(tea.KeyTab))
		if cmd != nil {
			t.Fatalf("tab issued a command at %s", form.FocusID())
		}
	}
	t.Fatalf("focus %s, want %s", form.FocusID(), id)
	return form
}

func tabToConfirm(t *testing.T, form tui.Form, label string) tui.Form {
	t.Helper()
	for i := 0; i < 4; i++ {
		if form.ConfirmLabel() == label {
			return form
		}
		var cmd tea.Cmd
		form, cmd = form.Update(press(tea.KeyTab))
		if cmd != nil {
			t.Fatal("confirm tab issued a command")
		}
	}
	t.Fatalf("confirm %s, want %s", form.ConfirmLabel(), label)
	return form
}

func typeText(t *testing.T, form tui.Form, text string) tui.Form {
	t.Helper()
	for _, r := range text {
		var cmd tea.Cmd
		form, cmd = form.Update(letter(string(r)))
		if cmd != nil {
			t.Fatal("text issued a command")
		}
	}
	return form
}
