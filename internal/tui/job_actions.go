package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/jedrz/changegraph/internal/engine"
)

const (
	jobLabelQueued  = "queued"
	jobLabelRunning = "running"
	jobLabelWait    = "wait"
	jobLabelError   = "error"
	jobLabelCancel  = "cancel"

	jobOriginDirect = "direct"
	jobOriginList   = "list"

	jobNoticeNone = "Brak zadań"
	jobNoticeIdle = "zadanie nieaktywne"
	jobChoiceNo   = "Nie"
	jobChoiceYes  = "Tak"
)

// JobCanceller stops one analysis job.
// The TUI owns this port. Callers pass an engine service or a test double.
type JobCanceller interface {
	CancelJob(ctx context.Context, id engine.JobID) error
}

// JobStatusMsg is the result of cancelling one job.
// Status is the visible label when Err is nil.
type JobStatusMsg struct {
	ID        engine.JobID
	CommandID string
	Status    string
	Err       error
}

// JobRow is one job shown in the picker, including its visible status.
type JobRow struct {
	ID     engine.JobID
	State  engine.JobState
	Label  string
	Active bool
}

// JobAction picks one job and asks before cancelling it.
// The default confirmation is Nie. No key cancels every job.
type JobAction struct {
	open       bool
	listing    bool
	confirming bool
	inFlight   bool
	settled    bool
	origin     string
	focus      int
	highlight  int
	pending    engine.JobID
	commandID  string
	notice     string
	jobs       []engine.Job
	cancelled  []engine.JobID
	canceller  JobCanceller
}

// JobStateLabel maps an engine job state onto the visible status.
// Unknown states stay as given.
func JobStateLabel(state engine.JobState) string {
	switch state {
	case engine.JobQueued:
		return jobLabelQueued
	case engine.JobRunning, engine.JobValidating:
		return jobLabelRunning
	case engine.JobRetryWait:
		return jobLabelWait
	case engine.JobFailed, engine.JobInterrupted:
		return jobLabelError
	case engine.JobCancelled:
		return jobLabelCancel
	case engine.JobSucceeded:
		return "succeeded"
	default:
		return string(state)
	}
}

func jobActive(state engine.JobState) bool {
	switch state {
	case engine.JobQueued, engine.JobRunning, engine.JobValidating, engine.JobRetryWait:
		return true
	default:
		return false
	}
}

// OpenJobCancel opens a confirm for the selected active job.
// Without a selected active job it opens the job list and cancels nothing.
func OpenJobCancel(jobs []engine.Job, selected engine.JobID, canceller JobCanceller) JobAction {
	j := JobAction{
		open:      true,
		jobs:      append([]engine.Job(nil), jobs...),
		canceller: canceller,
	}
	if selected != "" && j.indexOf(selected) >= 0 && jobActive(j.stateOf(selected)) {
		j.origin = jobOriginDirect
		j.highlight = j.indexOf(selected)
		j.pending = selected
		j.confirming = true
		return j
	}
	j.origin = jobOriginList
	j.listing = true
	if i := j.indexOf(selected); i >= 0 {
		j.highlight = i
	}
	return j
}

// Update handles the job list, the confirm dialog, and a later status message.
// Cancel runs in the returned command, so a long job does not block the next key.
func (j JobAction) Update(msg tea.Msg) (JobAction, tea.Cmd) {
	switch msg := msg.(type) {
	case JobStatusMsg:
		return j.applyStatus(msg), nil
	case tea.PasteMsg, tea.PasteStartMsg, tea.PasteEndMsg, tea.KeyReleaseMsg:
		return j, nil
	case tea.KeyPressMsg:
		return j.updateKey(msg)
	default:
		return j, nil
	}
}

// Open reports whether the job overlay still has focus.
func (j JobAction) Open() bool { return j.open }

// Listing reports whether the job picker is showing.
func (j JobAction) Listing() bool { return j.listing }

// Confirming reports whether Nie/Tak has focus.
func (j JobAction) Confirming() bool { return j.confirming }

// ConfirmLabel is the focused confirm choice. The default is Nie.
func (j JobAction) ConfirmLabel() string {
	if !j.confirming {
		return ""
	}
	if j.focus == 0 {
		return jobChoiceNo
	}
	return jobChoiceYes
}

// Notice is the status line.
func (j JobAction) Notice() string { return j.notice }

// Pending is the job the confirm dialog is about.
func (j JobAction) Pending() engine.JobID { return j.pending }

// InFlight reports whether a cancel command is still running.
func (j JobAction) InFlight() bool { return j.inFlight }

// Cancelled lists jobs cancelled by this overlay, one id at a time.
func (j JobAction) Cancelled() []engine.JobID {
	return append([]engine.JobID(nil), j.cancelled...)
}

// Rows returns every job and its visible status.
func (j JobAction) Rows() []JobRow {
	out := make([]JobRow, len(j.jobs))
	for i, job := range j.jobs {
		out[i] = JobRow{
			ID:     job.ID,
			State:  job.State,
			Label:  JobStateLabel(job.State),
			Active: jobActive(job.State),
		}
	}
	return out
}

func (j JobAction) updateKey(k tea.KeyPressMsg) (JobAction, tea.Cmd) {
	if !j.open {
		return j, nil
	}
	if j.confirming {
		return j.confirmKey(k)
	}
	if j.listing {
		return j.listKey(k)
	}
	action, _ := DispatchAction(k, KeyContext{Panel: ScopeList}, ActionAvailability{})
	if action == ActionQuit {
		return j, GuardedQuit(nil)
	}
	return j, nil
}

func (j JobAction) listKey(k tea.KeyPressMsg) (JobAction, tea.Cmd) {
	action, consumed := DispatchAction(k, KeyContext{Panel: ScopeList}, ActionAvailability{})
	if action == ActionQuit {
		return j, GuardedQuit(nil)
	}
	if !consumed {
		return j, nil
	}
	switch action {
	case ActionListPrevious:
		return j.moveHighlight(-1), nil
	case ActionListNext:
		return j.moveHighlight(1), nil
	case ActionNavigationOpen, ActionJobCancelOpen:
		return j.beginHighlighted(), nil
	case ActionNavigationDismiss:
		j.open = false
		j.listing = false
		return j, nil
	default:
		return j, nil
	}
}

func (j JobAction) confirmKey(k tea.KeyPressMsg) (JobAction, tea.Cmd) {
	action, consumed := DispatchAction(k, KeyContext{Modal: ScopeConfirm}, ActionAvailability{})
	if action == ActionQuit {
		return j, GuardedQuit(nil)
	}
	if !consumed {
		return j, nil
	}
	switch action {
	case ActionConfirmPrevious:
		return j.moveConfirm(-1), nil
	case ActionConfirmNext:
		return j.moveConfirm(1), nil
	case ActionConfirmActivate:
		if j.focus == 0 {
			return j.decline(), nil
		}
		return j.issue()
	case ActionConfirmBack:
		return j.decline(), nil
	default:
		return j, nil
	}
}

func (j JobAction) moveHighlight(delta int) JobAction {
	if len(j.jobs) == 0 {
		return j
	}
	next := j.highlight + delta
	if next < 0 || next >= len(j.jobs) {
		return j
	}
	j.highlight = next
	return j
}

func (j JobAction) moveConfirm(delta int) JobAction {
	j.focus += delta
	if j.focus < 0 {
		j.focus = 0
	}
	if j.focus > 1 {
		j.focus = 1
	}
	return j
}

func (j JobAction) beginHighlighted() JobAction {
	if len(j.jobs) == 0 {
		j.notice = jobNoticeNone
		return j
	}
	job := j.jobs[j.highlight]
	if !jobActive(job.State) {
		j.notice = jobNoticeIdle
		return j
	}
	j.pending = job.ID
	j.confirming = true
	j.listing = false
	j.focus = 0
	j.notice = ""
	return j
}

func (j JobAction) decline() JobAction {
	j.confirming = false
	j.focus = 0
	j.notice = ""
	if j.origin == jobOriginList {
		j.listing = true
		return j
	}
	j.open = false
	return j
}

func (j JobAction) issue() (JobAction, tea.Cmd) {
	if j.inFlight || j.settled || j.canceller == nil || !jobActive(j.stateOf(j.pending)) {
		return j, nil
	}
	id := j.pending
	cmdID := nextCommandID()
	canceller := j.canceller
	j.commandID = cmdID
	j.inFlight = true
	j.confirming = false
	j.listing = false
	return j, func() tea.Msg {
		err := canceller.CancelJob(context.Background(), id)
		status := jobLabelCancel
		if err != nil {
			status = ""
		}
		return JobStatusMsg{ID: id, CommandID: cmdID, Status: status, Err: err}
	}
}

func (j JobAction) applyStatus(msg JobStatusMsg) JobAction {
	if msg.CommandID == "" || msg.CommandID != j.commandID || j.settled {
		return j
	}
	j.settled = true
	j.inFlight = false
	if msg.Err != nil {
		j.notice = msg.Err.Error()
		return j
	}
	if msg.ID != j.pending {
		return j
	}
	j.cancelled = append(j.cancelled, msg.ID)
	for i := range j.jobs {
		if j.jobs[i].ID == msg.ID {
			j.jobs[i].State = engine.JobCancelled
		}
	}
	j.listing = true
	return j
}

func (j JobAction) indexOf(id engine.JobID) int {
	if id == "" {
		return -1
	}
	for i, job := range j.jobs {
		if job.ID == id {
			return i
		}
	}
	return -1
}

func (j JobAction) stateOf(id engine.JobID) engine.JobState {
	i := j.indexOf(id)
	if i < 0 {
		return ""
	}
	return j.jobs[i].State
}
