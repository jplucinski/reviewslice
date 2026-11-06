package tui

import (
	"context"
	"errors"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
)

const (
	fieldTarget    = "target"
	fieldSnapshot  = "snapshot"
	fieldRationale = "rationale"
	fieldComment   = "comment"
	fieldScope     = "scope"
	fieldModel     = "model"
	fieldCost      = "cost"
	fieldSave      = "save"
	fieldCancel    = "cancel"

	errRationale = "uzasadnienie jest wymagane"
	errScope     = "zakres jest wymagany"
)

// errUnknownResult means a command was sent and its result was not confirmed.
var errUnknownResult = errors.New("Wynik nieznany")

type fieldKind int

const (
	kindReadOnly fieldKind = iota
	kindLine
	kindText
	kindCheck
	kindRadio
	kindButton
)

type field struct {
	id     string
	group  string
	label  string
	value  string
	text   string
	kind   fieldKind
	on     bool
	submit bool
	cancel bool
}

// Form is one decision, waiver, analysis, or feedback form.
// Typed text stays in the focused field. Submit happens only on Zapisz or Uruchom.
type Form struct {
	action    ActionID
	ctx       context.Context
	commands  ReviewCommands
	worker    Worker
	sessionID engine.SessionID
	actor     engine.Actor
	target    review.NodeID
	snapshot  review.SnapshotRef
	version   engine.Version
	controls  []field
	focus     int
	dirty     bool
	errText   string
	confirm   *confirmPrompt
	closed    bool
	pending   bool
	submitted bool
	conflict  bool
	unknown   bool
	commandID string
}

// Action reports which shortcut opened the form.
func (f Form) Action() ActionID { return f.action }

// FocusID is the focused control. Read-only target and snapshot are never focused.
func (f Form) FocusID() string {
	if f.focus < 0 || f.focus >= len(f.controls) {
		return ""
	}
	return f.controls[f.focus].id
}

// FocusLabel is the visible label of the focused control.
func (f Form) FocusLabel() string {
	if f.focus < 0 || f.focus >= len(f.controls) {
		return ""
	}
	return f.controls[f.focus].label
}

// Text returns the current text of a control.
func (f Form) Text(id string) string {
	if i := f.index(id); i >= 0 {
		return f.controls[i].text
	}
	return ""
}

// On reports whether a checkbox or radio is selected.
func (f Form) On(id string) bool {
	if i := f.index(id); i >= 0 {
		return f.controls[i].on
	}
	return false
}

// Error is the validation message. An invalid submit keeps the entered text.
func (f Form) Error() string { return f.errText }

// Dirty reports whether the user changed a field.
func (f Form) Dirty() bool { return f.dirty }

// Closed reports whether the form was cancelled.
func (f Form) Closed() bool { return f.closed }

// Submitted reports a successful human engine call.
func (f Form) Submitted() bool { return f.submitted }

// Conflict reports a version or snapshot clash. The entered rationale stays in place.
func (f Form) Conflict() bool { return f.conflict }

// Unknown reports a sent command whose result was not confirmed.
func (f Form) Unknown() bool { return f.unknown }

// CommandID is the id of the in-flight or last submitted command.
func (f Form) CommandID() string { return f.commandID }

// Version is the session version the form will send on the next submit.
func (f Form) Version() engine.Version { return f.version }

// ConfirmLabel is the focused confirm button, or empty when no question is open.
func (f Form) ConfirmLabel() string {
	if f.confirm == nil {
		return ""
	}
	return f.confirm.label()
}

// ConfirmQuestion is the open confirm text, or empty when no question is open.
func (f Form) ConfirmQuestion() string {
	if f.confirm == nil {
		return ""
	}
	return f.confirm.question
}

// Update applies a key, a paste, or an engine result.
// Letters and paste do not open another action and do not submit.
func (f Form) Update(msg tea.Msg) (Form, tea.Cmd) {
	if f.closed {
		return f, nil
	}
	f = f.clone()
	switch msg := msg.(type) {
	case EngineMsg:
		return f.applyResult(msg), nil
	case tea.PasteMsg:
		if f.confirm != nil {
			return f, nil
		}
		return f.insert(msg.Content), nil
	case tea.PasteStartMsg, tea.PasteEndMsg, tea.KeyReleaseMsg:
		return f, nil
	case tea.KeyPressMsg:
		if f.confirm != nil {
			return f.updateConfirm(msg)
		}
		return f.updateKey(msg)
	default:
		return f, nil
	}
}

func (f Form) clone() Form {
	f.controls = append([]field(nil), f.controls...)
	if f.confirm != nil {
		c := *f.confirm
		f.confirm = &c
	}
	return f
}

func (f Form) updateKey(k tea.KeyPressMsg) (Form, tea.Cmd) {
	action, consumed := DispatchAction(k, KeyContext{Field: f.scope()}, ActionAvailability{})
	if consumed {
		return f.apply(action)
	}
	if !insertsText(f.scope()) {
		return f, nil
	}
	if k.Code == tea.KeyBackspace {
		return f.backspace(), nil
	}
	if k.Text != "" && !k.Mod.Contains(tea.ModCtrl) && !k.Mod.Contains(tea.ModAlt) {
		return f.insert(k.Text), nil
	}
	return f, nil
}

func (f Form) apply(action ActionID) (Form, tea.Cmd) {
	switch action {
	case ActionFormNext:
		return f.move(1), nil
	case ActionFormPrevious:
		return f.move(-1), nil
	case ActionFormNewline:
		return f.insert("\n"), nil
	case ActionFormActivate:
		return f.activate()
	case ActionFormToggle:
		return f.toggle(), nil
	case ActionFormCancel:
		return f.cancel(), nil
	case ActionQuit:
		return f.requestQuit()
	default:
		return f, nil
	}
}

func (f Form) updateConfirm(k tea.KeyPressMsg) (Form, tea.Cmd) {
	action, consumed := DispatchAction(k, KeyContext{Modal: ScopeConfirm}, ActionAvailability{})
	if !consumed || f.confirm == nil {
		return f, nil
	}
	if action == ActionQuit {
		return f.requestQuit()
	}
	switch action {
	case ActionConfirmNext:
		f.confirm.focus = (f.confirm.focus + 1) % len(f.confirm.options)
	case ActionConfirmPrevious:
		f.confirm.focus = (f.confirm.focus - 1 + len(f.confirm.options)) % len(f.confirm.options)
	case ActionConfirmBack:
		f.confirm = nil
	case ActionConfirmActivate:
		return f.activateConfirm()
	}
	return f, nil
}

func (f Form) activateConfirm() (Form, tea.Cmd) {
	if f.confirm == nil {
		return f, nil
	}
	label := f.confirm.label()
	kind := f.confirm.kind
	switch label {
	case "Wróć", "Wyjdź i sprawdź po powrocie":
		if label == "Wróć" {
			f.confirm = nil
		}
		return f, nil
	case "Sprawdź status":
		if f.pending {
			return f, nil
		}
		f.confirm = nil
		f.pending = true
		return f, f.command()
	case "Wyjdź":
		f.confirm = nil
		f.closed = true
		return f, leaveWorker(f.worker)
	default:
		if kind == confirmQuit {
			return f, nil
		}
		f.confirm = nil
		f.closed = true
		return f, nil
	}
}

func (f Form) requestQuit() (Form, tea.Cmd) {
	if f.confirm != nil && (f.confirm.kind == confirmQuit || f.confirm.kind == confirmUnknown) {
		return f, nil
	}
	if f.unknown {
		f.confirm = unknownPrompt()
		return f, nil
	}
	if f.dirty {
		f.confirm = quitPrompt()
		return f, nil
	}
	return f, leaveWorker(f.worker)
}

func (f Form) activate() (Form, tea.Cmd) {
	if f.focus < 0 || f.focus >= len(f.controls) {
		return f, nil
	}
	c := f.controls[f.focus]
	if c.kind != kindButton {
		return f, nil
	}
	if c.cancel {
		return f.cancel(), nil
	}
	if c.submit {
		return f.submit()
	}
	return f, nil
}

func (f Form) submit() (Form, tea.Cmd) {
	if f.pending || f.submitted {
		return f, nil
	}
	if f.unknown {
		f.confirm = unknownPrompt()
		return f, nil
	}
	if id, msg, bad := f.invalid(); bad {
		f.errText = msg
		if idx := f.index(id); idx >= 0 {
			f.focus = idx
		}
		return f, nil
	}
	if f.commandID == "" {
		f.commandID = nextCommandID()
	}
	f.pending = true
	return f, f.command()
}

func (f Form) invalid() (string, string, bool) {
	switch f.action {
	case ActionReviewOpen, ActionWaiverOpen:
		if strings.TrimSpace(f.Text(fieldRationale)) == "" {
			return fieldRationale, errRationale, true
		}
	case ActionAnalysisOpen:
		if strings.TrimSpace(f.Text(fieldScope)) == "" {
			return fieldScope, errScope, true
		}
	}
	return "", "", false
}

func (f Form) command() tea.Cmd {
	cmdID := f.commandID
	ctx := f.ctx
	commands := f.commands
	sessionID := f.sessionID
	version := f.version
	switch f.action {
	case ActionAnalysisOpen:
		req := engine.RequestAnalysisCommand{
			CommandID:  cmdID,
			SessionID:  f.sessionID,
			AnalysisID: strings.TrimSpace(f.Text(fieldScope)),
		}
		return func() tea.Msg {
			if err := ctx.Err(); err != nil {
				return EngineMsg{CommandID: cmdID, Version: version, Err: err}
			}
			if commands == nil {
				return EngineMsg{CommandID: cmdID, Version: version, Err: errors.New("review commands are required")}
			}
			ref, err := commands.RequestAnalysis(ctx, req)
			if err != nil {
				return failureMsg(ctx, cmdID, sessionID, commands, version, err)
			}
			return EngineMsg{CommandID: cmdID, Version: version, JobID: ref.ID}
		}
	case ActionFeedbackOpen:
		req := engine.FeedbackCommand{
			CommandID:       cmdID,
			SessionID:       f.sessionID,
			TargetID:        f.target,
			Verdict:         engine.FeedbackVerdict(f.radio("verdict")),
			Comment:         f.Text(fieldComment),
			ExpectedVersion: version,
			Snapshot:        f.snapshot,
		}
		actor := f.actor
		return func() tea.Msg {
			return callResult(ctx, cmdID, sessionID, commands, func() (engine.CommandResult, error) {
				if commands == nil {
					return engine.CommandResult{}, errors.New("review commands are required")
				}
				return commands.RecordFeedback(ctx, req, actor)
			})
		}
	default:
		req := engine.DecisionCommand{
			CommandID:       cmdID,
			SessionID:       f.sessionID,
			NodeID:          f.target,
			Status:          f.radio("status"),
			Reason:          f.Text(fieldRationale),
			ExpectedVersion: version,
			Snapshot:        f.snapshot,
			ObligationIDs:   f.checks("obligation"),
		}
		actor := f.actor
		return func() tea.Msg {
			return callResult(ctx, cmdID, sessionID, commands, func() (engine.CommandResult, error) {
				if commands == nil {
					return engine.CommandResult{}, errors.New("review commands are required")
				}
				return commands.RecordDecision(ctx, req, actor)
			})
		}
	}
}

func callResult(ctx context.Context, cmdID string, sessionID engine.SessionID, commands ReviewCommands, run func() (engine.CommandResult, error)) EngineMsg {
	if err := ctx.Err(); err != nil {
		return EngineMsg{CommandID: cmdID, Err: err}
	}
	if commands == nil {
		return EngineMsg{CommandID: cmdID, Err: errors.New("review commands are required")}
	}
	res, err := run()
	if err != nil {
		return failureMsg(ctx, cmdID, sessionID, commands, res.Version, err)
	}
	return EngineMsg{CommandID: cmdID, Version: res.Version}
}

func failureMsg(ctx context.Context, cmdID string, sessionID engine.SessionID, commands ReviewCommands, fallback engine.Version, err error) EngineMsg {
	if errors.Is(err, engine.ErrVersionConflict) || errors.Is(err, engine.ErrStaleSnapshot) {
		msg := EngineMsg{CommandID: cmdID, Version: fallback, Conflict: true, Err: err}
		if commands != nil && ctx.Err() == nil {
			agg, loadErr := commands.LoadSession(ctx, sessionID)
			if loadErr == nil {
				if agg.Version != 0 {
					msg.Version = agg.Version
				}
				msg.Snapshot = agg.Snapshot
			}
		}
		return msg
	}
	if knownFailure(err) {
		return EngineMsg{CommandID: cmdID, Version: fallback, Err: err}
	}
	return EngineMsg{CommandID: cmdID, Unknown: true, Err: errUnknownResult}
}

func knownFailure(err error) bool {
	return errors.Is(err, engine.ErrIdempotencyConflict) ||
		errors.Is(err, engine.ErrHumanActorRequired) ||
		errors.Is(err, engine.ErrAgentActorRequired) ||
		errors.Is(err, engine.ErrRationaleRequired) ||
		errors.Is(err, engine.ErrDecisionStatus) ||
		errors.Is(err, engine.ErrFeedbackVerdict) ||
		errors.Is(err, engine.ErrSessionStoreRequired) ||
		errors.Is(err, engine.ErrQueueFull) ||
		errors.Is(err, engine.ErrJobNotFound)
}

func (f Form) applyResult(msg EngineMsg) Form {
	if msg.Actor.Kind == review.AuthorAgent {
		return f
	}
	f.pending = false
	if msg.Conflict {
		f.submitted = false
		f.conflict = true
		f.unknown = false
		f.errText = engine.ErrVersionConflict.Error()
		if errors.Is(msg.Err, engine.ErrStaleSnapshot) {
			f.errText = engine.ErrStaleSnapshot.Error()
		}
		if msg.Version != 0 {
			f.version = msg.Version
		}
		if msg.Snapshot != (review.SnapshotRef{}) {
			f.snapshot = msg.Snapshot
			if i := f.index(fieldSnapshot); i >= 0 {
				f.controls[i].text = snapshotText(msg.Snapshot)
			}
		}
		return f
	}
	if msg.Unknown {
		f.submitted = false
		f.conflict = false
		f.unknown = true
		f.errText = errUnknownResult.Error()
		f.confirm = unknownPrompt()
		return f
	}
	if msg.Version != 0 {
		f.version = msg.Version
	}
	if msg.Err != nil {
		f.errText = msg.Err.Error()
		f.submitted = false
		return f
	}
	f.submitted = true
	f.conflict = false
	f.unknown = false
	f.errText = ""
	f.confirm = nil
	return f
}

func (f Form) cancel() Form {
	if f.confirm != nil {
		f.confirm = nil
		return f
	}
	if f.dirty {
		f.confirm = discardPrompt()
		return f
	}
	f.closed = true
	return f
}

func (f Form) move(delta int) Form {
	n := len(f.controls)
	if n == 0 {
		return f
	}
	i := f.focus
	for step := 0; step < n; step++ {
		i = (i + delta + n) % n
		if f.controls[i].kind != kindReadOnly {
			f.focus = i
			return f
		}
	}
	return f
}

func (f Form) insert(s string) Form {
	if s == "" || f.focus < 0 || f.focus >= len(f.controls) {
		return f
	}
	kind := f.controls[f.focus].kind
	if kind != kindLine && kind != kindText {
		return f
	}
	f.controls[f.focus].text += s
	f.dirty = true
	f.errText = ""
	return f
}

func (f Form) backspace() Form {
	if f.focus < 0 || f.focus >= len(f.controls) {
		return f
	}
	kind := f.controls[f.focus].kind
	if kind != kindLine && kind != kindText {
		return f
	}
	runes := []rune(f.controls[f.focus].text)
	if len(runes) == 0 {
		return f
	}
	f.controls[f.focus].text = string(runes[:len(runes)-1])
	f.dirty = true
	f.errText = ""
	return f
}

func (f Form) toggle() Form {
	if f.focus < 0 || f.focus >= len(f.controls) {
		return f
	}
	c := f.controls[f.focus]
	switch c.kind {
	case kindCheck:
		f.controls[f.focus].on = !c.on
	case kindRadio:
		if c.on {
			return f
		}
		for i := range f.controls {
			if f.controls[i].kind == kindRadio && f.controls[i].group == c.group {
				f.controls[i].on = i == f.focus
			}
		}
	default:
		return f
	}
	f.dirty = true
	f.errText = ""
	return f
}

func (f Form) scope() InputScope {
	if f.focus < 0 || f.focus >= len(f.controls) {
		return ScopeFormField
	}
	switch f.controls[f.focus].kind {
	case kindText:
		return ScopeFormRationale
	case kindCheck, kindRadio:
		return ScopeFormCheck
	case kindButton:
		return ScopeFormButton
	default:
		return ScopeFormField
	}
}

func (f Form) index(id string) int {
	for i := range f.controls {
		if f.controls[i].id == id {
			return i
		}
	}
	return -1
}

func (f Form) radio(group string) string {
	for _, c := range f.controls {
		if c.kind == kindRadio && c.group == group && c.on {
			return c.value
		}
	}
	return ""
}

func (f Form) checks(group string) []review.RequirementID {
	var out []review.RequirementID
	for _, c := range f.controls {
		if c.kind == kindCheck && c.group == group && c.on {
			out = append(out, review.RequirementID(c.value))
		}
	}
	return out
}

func formControls(action ActionID, in FormInput) []field {
	target := field{id: fieldTarget, label: "Cel", text: string(in.Target), kind: kindReadOnly}
	snap := field{id: fieldSnapshot, label: "Snapshot", text: snapshotText(in.Snapshot), kind: kindReadOnly}
	save := func(label string) field {
		return field{id: fieldSave, label: label, kind: kindButton, submit: true}
	}
	cancel := field{id: fieldCancel, label: "Anuluj", kind: kindButton, cancel: true}
	switch action {
	case ActionAnalysisOpen:
		return []field{
			{id: fieldScope, label: "Zakres", kind: kindLine},
			{id: fieldModel, label: "Model", kind: kindLine},
			{id: fieldCost, label: "Limit kosztu", kind: kindLine},
			save("Uruchom"),
			cancel,
		}
	case ActionFeedbackOpen:
		controls := []field{target, snap}
		controls = append(controls, radios("verdict", []radioOption{
			{id: "verdict.correct", value: string(engine.FeedbackCorrect), label: "correct"},
			{id: "verdict.incorrect", value: string(engine.FeedbackIncorrect), label: "incorrect"},
			{id: "verdict.missing", value: string(engine.FeedbackMissing), label: "missing"},
		})...)
		controls = append(controls,
			field{id: fieldComment, label: "Komentarz", kind: kindText},
			save("Zapisz"),
			cancel,
		)
		return controls
	default:
		status := []radioOption{
			{id: "status.human_review", value: engine.DecisionHumanReview, label: "human_review"},
			{id: "status.accepted_risk", value: engine.DecisionAcceptedRisk, label: "accepted_risk"},
		}
		if action == ActionWaiverOpen {
			status = []radioOption{{id: "status.waived", value: engine.DecisionWaived, label: "waived"}}
		}
		controls := []field{target, snap}
		controls = append(controls, radios("status", status)...)
		for _, id := range in.Obligations {
			controls = append(controls, field{
				id:    "obligation." + string(id),
				group: "obligation",
				label: string(id),
				value: string(id),
				kind:  kindCheck,
			})
		}
		controls = append(controls,
			field{id: fieldRationale, label: "Uzasadnienie", kind: kindText},
			save("Zapisz"),
			cancel,
		)
		return controls
	}
}

type radioOption struct {
	id    string
	value string
	label string
}

func radios(group string, options []radioOption) []field {
	out := make([]field, 0, len(options))
	for i, opt := range options {
		out = append(out, field{
			id:    opt.id,
			group: group,
			label: opt.label,
			value: opt.value,
			kind:  kindRadio,
			on:    i == 0,
		})
	}
	return out
}

func focusFirst(controls []field) int {
	for i, c := range controls {
		if c.kind != kindReadOnly {
			return i
		}
	}
	return 0
}

func snapshotText(snap review.SnapshotRef) string {
	return string(snap.RepoID) + " " + snap.BaseSHA + ".." + snap.HeadSHA
}
