package tui

import (
	"strings"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
)

// KnownActions is every ActionID the registry must cover.
func KnownActions() []ActionID {
	return []ActionID{
		ActionPaletteOpen,
		ActionHelpOpen,
		ActionSearchOpen,
		ActionFilterOpen,
		ActionHistoryBack,
		ActionHistoryForward,
		ActionReviewOpen,
		ActionWaiverOpen,
		ActionAnalysisOpen,
		ActionFeedbackOpen,
		ActionJobCancelOpen,
		ActionQuit,
		ActionListPrevious,
		ActionListNext,
		ActionListFirst,
		ActionListLast,
		ActionListPageUp,
		ActionListPageDown,
		ActionNavigationOpen,
		ActionNavigationParent,
		ActionFocusNext,
		ActionFocusPrevious,
		ActionNavigationDismiss,
		ActionViewportLineUp,
		ActionViewportLineDown,
		ActionViewportLeft,
		ActionViewportRight,
		ActionViewportPageUp,
		ActionViewportPageDown,
		ActionViewportTop,
		ActionViewportBottom,
		ActionEvidenceModeNext,
		ActionEvidenceReturn,
		ActionSearchCursorLeft,
		ActionSearchCursorRight,
		ActionSearchCursorHome,
		ActionSearchCursorEnd,
		ActionSearchDeleteBack,
		ActionSearchDeleteFwd,
		ActionSearchResultPrev,
		ActionSearchResultNext,
		ActionSearchOpenResult,
		ActionSearchClose,
		ActionFilterNext,
		ActionFilterPrevious,
		ActionFilterToggle,
		ActionFilterOptionPrev,
		ActionFilterOptionNext,
		ActionFilterActivate,
		ActionFilterCancel,
		ActionHelpLineUp,
		ActionHelpLineDown,
		ActionHelpPageUp,
		ActionHelpPageDown,
		ActionHelpClose,
		ActionFormNext,
		ActionFormPrevious,
		ActionFormNewline,
		ActionFormActivate,
		ActionFormToggle,
		ActionFormCancel,
		ActionConfirmNext,
		ActionConfirmPrevious,
		ActionConfirmActivate,
		ActionConfirmBack,
	}
}

// CommandBar is the shortcut row taken from the list registry.
func CommandBar() []BindingSpec {
	want := []ActionID{ActionPaletteOpen, ActionHelpOpen, ActionSearchOpen, ActionQuit}
	var out []BindingSpec
	for _, id := range want {
		for _, spec := range Registry() {
			if spec.Scope != ScopeList || spec.Action != id {
				continue
			}
			stroke := ""
			if keys := spec.Binding.Keys(); len(keys) > 0 {
				stroke = keys[0]
			}
			if strings.Contains(stroke, "ctrl+") {
				continue
			}
			out = append(out, spec)
			break
		}
	}
	return out
}

// BarPress returns the action for one command-bar button. Index 0 is the palette.
func BarPress(index int) (ActionID, bool) {
	bar := CommandBar()
	if index < 0 || index >= len(bar) {
		return "", false
	}
	return bar[index].Action, true
}

// CommandBarText renders the bar with the Bubbles help view.
func CommandBarText(noColor bool) string {
	return renderHelp(barBindings(), false, noColor)
}

// HelpText renders the bindings of one scope. Disabled actions keep their reason.
func HelpText(scope InputScope, available ActionAvailability, noColor bool) string {
	var bindings []key.Binding
	var notes []string
	for _, spec := range Registry() {
		if spec.Scope != scope {
			continue
		}
		if reason, blocked := available.Reason(spec.Action); blocked {
			notes = append(notes, spec.Binding.Help().Key+" "+spec.Help+" "+reason)
			continue
		}
		bindings = append(bindings, spec.Binding)
	}
	body := ""
	if len(bindings) > 0 {
		body = renderHelp(bindings, true, noColor)
	}
	if len(notes) == 0 {
		return body
	}
	if body != "" {
		body += "\n"
	}
	return body + strings.Join(notes, "\n")
}

// HistoryFallback is the history binding that does not use Alt.
func HistoryFallback(scope InputScope) (stroke, label string, ok bool) {
	for _, spec := range Registry() {
		if spec.Scope != scope || spec.Action != ActionHistoryBack {
			continue
		}
		for _, keystroke := range spec.Binding.Keys() {
			if strings.Contains(keystroke, "alt+") {
				continue
			}
			return spec.Binding.Help().Key, spec.Help, true
		}
	}
	return "", "", false
}

func barBindings() []key.Binding {
	bar := CommandBar()
	out := make([]key.Binding, 0, len(bar))
	for _, spec := range bar {
		out = append(out, spec.Binding)
	}
	return out
}

func renderHelp(bindings []key.Binding, full, noColor bool) string {
	view := help.New()
	view.ShowAll = full
	view.SetWidth(96)
	if noColor {
		view.Styles = help.Styles{}
	}
	if full {
		return view.FullHelpView([][]key.Binding{bindings})
	}
	return view.ShortHelpView(bindings)
}
