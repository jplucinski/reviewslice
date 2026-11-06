package tui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/jedrz/changegraph/internal/engine"
)

const (
	filterHide   = "hide-unknown"
	filterOption = "option"
	filterApply  = "apply"
	filterClear  = "clear"
	optionAll    = "all"
)

type filterKind int

const (
	filterCheck filterKind = iota
	filterList
	filterButton
)

type filterControl struct {
	id    string
	label string
	kind  filterKind
}

// FilterRow is one list row the filter panel can hide.
// Unknown stays on the row. Hiding it does not change coverage or recorded decisions.
type FilterRow struct {
	ID      string
	Title   string
	Option  string
	Unknown bool
}

// FilterPanel is the draft filter sheet.
// Apply and Cancel leave the coverage denominator and recorded decisions unchanged.
type FilterPanel struct {
	open          bool
	focus         int
	controls      []filterControl
	hideDraft     bool
	hideApplied   bool
	optionDraft   string
	optionApplied string
	options       []string
	rows          []FilterRow
	shown         []FilterRow
	coverage      engine.CoverageReport
	decisions     []string
	place         ViewAnchor
}

// OpenFilters opens a filter sheet over the current list.
// The coverage report and decisions are retained as given.
func OpenFilters(anchor ViewAnchor, coverage engine.CoverageReport, decisions []string, rows []FilterRow) FilterPanel {
	options := []string{optionAll}
	seen := map[string]bool{optionAll: true}
	for _, row := range rows {
		if row.Option == "" || seen[row.Option] {
			continue
		}
		seen[row.Option] = true
		options = append(options, row.Option)
	}
	p := FilterPanel{
		open:          true,
		optionDraft:   optionAll,
		optionApplied: optionAll,
		options:       options,
		rows:          append([]FilterRow(nil), rows...),
		coverage:      coverage,
		decisions:     append([]string(nil), decisions...),
		place:         cloneAnchor(anchor),
		controls: []filterControl{
			{id: filterHide, label: "Ukryj unknown", kind: filterCheck},
			{id: filterOption, label: "Opcja", kind: filterList},
			{id: filterApply, label: "Zastosuj", kind: filterButton},
			{id: filterClear, label: "Wyczyść", kind: filterButton},
		},
	}
	p.shown = p.project()
	return p
}

// Update moves the filter focus or applies the focused button.
func (p FilterPanel) Update(msg tea.Msg) (FilterPanel, tea.Cmd) {
	if !p.open {
		return p, nil
	}
	switch msg := msg.(type) {
	case tea.PasteMsg, tea.PasteStartMsg, tea.PasteEndMsg, tea.KeyReleaseMsg:
		return p, nil
	case tea.KeyPressMsg:
		return p.updateKey(msg)
	default:
		return p, nil
	}
}

// Reopen shows the sheet again with the draft reset to the applied filters.
func (p FilterPanel) Reopen() FilterPanel {
	p.open = true
	p.focus = 0
	p.hideDraft = p.hideApplied
	p.optionDraft = p.optionApplied
	return p
}

// Open reports whether the sheet has focus.
func (p FilterPanel) Open() bool { return p.open }

// FocusLabel is the label of the focused control.
func (p FilterPanel) FocusLabel() string {
	if p.focus < 0 || p.focus >= len(p.controls) {
		return ""
	}
	return p.controls[p.focus].label
}

// DraftHidesUnknown reports the checkbox that is not applied yet.
func (p FilterPanel) DraftHidesUnknown() bool { return p.hideDraft }

// AppliedOption is the option committed by Zastosuj.
func (p FilterPanel) AppliedOption() string { return p.optionApplied }

// Shown is the list after the last Apply or Wyczyść.
func (p FilterPanel) Shown() []FilterRow {
	return append([]FilterRow(nil), p.shown...)
}

// Coverage is the report captured when the sheet opened.
func (p FilterPanel) Coverage() engine.CoverageReport { return p.coverage }

// Decisions are the recorded decisions captured when the sheet opened.
func (p FilterPanel) Decisions() []string {
	return append([]string(nil), p.decisions...)
}

// Place is the list focus and scroll. Filters do not move it.
func (p FilterPanel) Place() ViewAnchor { return cloneAnchor(p.place) }

func (p FilterPanel) updateKey(k tea.KeyPressMsg) (FilterPanel, tea.Cmd) {
	action, consumed := DispatchAction(k, KeyContext{Panel: ScopeFilter}, ActionAvailability{})
	if action == ActionQuit {
		return p, GuardedQuit(nil)
	}
	if !consumed {
		return p, nil
	}
	switch action {
	case ActionFilterNext:
		return p.move(1), nil
	case ActionFilterPrevious:
		return p.move(-1), nil
	case ActionFilterToggle:
		return p.toggle(), nil
	case ActionFilterOptionPrev:
		return p.stepOption(-1), nil
	case ActionFilterOptionNext:
		return p.stepOption(1), nil
	case ActionFilterActivate:
		return p.activate()
	case ActionFilterCancel:
		return p.cancel(), nil
	default:
		return p, nil
	}
}

func (p FilterPanel) move(delta int) FilterPanel {
	if len(p.controls) == 0 {
		return p
	}
	p.focus += delta
	if p.focus < 0 {
		p.focus = len(p.controls) - 1
	}
	if p.focus >= len(p.controls) {
		p.focus = 0
	}
	return p
}

func (p FilterPanel) toggle() FilterPanel {
	if p.controls[p.focus].kind != filterCheck {
		return p
	}
	p.hideDraft = !p.hideDraft
	return p
}

func (p FilterPanel) stepOption(delta int) FilterPanel {
	if len(p.options) == 0 {
		return p
	}
	idx := 0
	for i, opt := range p.options {
		if opt == p.optionDraft {
			idx = i
			break
		}
	}
	idx += delta
	if idx < 0 {
		idx = 0
	}
	if idx >= len(p.options) {
		idx = len(p.options) - 1
	}
	p.optionDraft = p.options[idx]
	return p
}

func (p FilterPanel) activate() (FilterPanel, tea.Cmd) {
	switch p.controls[p.focus].id {
	case filterApply:
		p.hideApplied = p.hideDraft
		p.optionApplied = p.optionDraft
		p.shown = p.project()
		p.open = false
	case filterClear:
		p.hideDraft = false
		p.hideApplied = false
		p.optionDraft = optionAll
		p.optionApplied = optionAll
		p.shown = p.project()
	}
	return p, nil
}

func (p FilterPanel) cancel() FilterPanel {
	p.hideDraft = p.hideApplied
	p.optionDraft = p.optionApplied
	p.open = false
	return p
}

func (p FilterPanel) project() []FilterRow {
	out := make([]FilterRow, 0, len(p.rows))
	for _, row := range p.rows {
		if p.hideApplied && row.Unknown {
			continue
		}
		if p.optionApplied != optionAll && row.Option != p.optionApplied {
			continue
		}
		out = append(out, row)
	}
	return out
}
