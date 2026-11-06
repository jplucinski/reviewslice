package tui

import (
	"fmt"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
)

// ActionID is one command the key registry can select.
type ActionID string

const (
	ActionPaletteOpen       ActionID = "palette.open"
	ActionHelpOpen          ActionID = "help.open"
	ActionSearchOpen        ActionID = "search.open"
	ActionFilterOpen        ActionID = "filter.open"
	ActionHistoryBack       ActionID = "history.back"
	ActionHistoryForward    ActionID = "history.forward"
	ActionReviewOpen        ActionID = "review.open"
	ActionWaiverOpen        ActionID = "waiver.open"
	ActionAnalysisOpen      ActionID = "analysis.open"
	ActionFeedbackOpen      ActionID = "feedback.open"
	ActionJobCancelOpen     ActionID = "job.cancel.open"
	ActionQuit              ActionID = "app.quit"
	ActionListPrevious      ActionID = "list.previous"
	ActionListNext          ActionID = "list.next"
	ActionListFirst         ActionID = "list.first"
	ActionListLast          ActionID = "list.last"
	ActionListPageUp        ActionID = "list.page.up"
	ActionListPageDown      ActionID = "list.page.down"
	ActionNavigationOpen    ActionID = "navigation.open"
	ActionNavigationParent  ActionID = "navigation.parent"
	ActionFocusNext         ActionID = "focus.next"
	ActionFocusPrevious     ActionID = "focus.previous"
	ActionNavigationDismiss ActionID = "navigation.dismiss"
	ActionViewportLineUp    ActionID = "viewport.line.up"
	ActionViewportLineDown  ActionID = "viewport.line.down"
	ActionViewportLeft      ActionID = "viewport.left"
	ActionViewportRight     ActionID = "viewport.right"
	ActionViewportPageUp    ActionID = "viewport.page.up"
	ActionViewportPageDown  ActionID = "viewport.page.down"
	ActionViewportTop       ActionID = "viewport.top"
	ActionViewportBottom    ActionID = "viewport.bottom"
	ActionEvidenceModeNext  ActionID = "evidence.mode.next"
	ActionEvidenceReturn    ActionID = "evidence.return"
	ActionSearchCursorLeft  ActionID = "search.cursor.left"
	ActionSearchCursorRight ActionID = "search.cursor.right"
	ActionSearchCursorHome  ActionID = "search.cursor.home"
	ActionSearchCursorEnd   ActionID = "search.cursor.end"
	ActionSearchDeleteBack  ActionID = "search.delete.backward"
	ActionSearchDeleteFwd   ActionID = "search.delete.forward"
	ActionSearchResultPrev  ActionID = "search.result.previous"
	ActionSearchResultNext  ActionID = "search.result.next"
	ActionSearchOpenResult  ActionID = "search.open.result"
	ActionSearchClose       ActionID = "search.close"
	ActionFilterNext        ActionID = "filter.next"
	ActionFilterPrevious    ActionID = "filter.previous"
	ActionFilterToggle      ActionID = "filter.toggle"
	ActionFilterOptionPrev  ActionID = "filter.option.previous"
	ActionFilterOptionNext  ActionID = "filter.option.next"
	ActionFilterActivate    ActionID = "filter.activate"
	ActionFilterCancel      ActionID = "filter.cancel"
	ActionHelpLineUp        ActionID = "help.line.up"
	ActionHelpLineDown      ActionID = "help.line.down"
	ActionHelpPageUp        ActionID = "help.page.up"
	ActionHelpPageDown      ActionID = "help.page.down"
	ActionHelpClose         ActionID = "help.close"
	ActionFormNext          ActionID = "form.next"
	ActionFormPrevious      ActionID = "form.previous"
	ActionFormNewline       ActionID = "form.newline"
	ActionFormActivate      ActionID = "form.activate"
	ActionFormToggle        ActionID = "form.toggle"
	ActionFormCancel        ActionID = "form.cancel"
	ActionConfirmNext       ActionID = "confirm.next"
	ActionConfirmPrevious   ActionID = "confirm.previous"
	ActionConfirmActivate   ActionID = "confirm.activate"
	ActionConfirmBack       ActionID = "confirm.back"
)

// InputScope is the surface that owns the current key.
type InputScope string

const (
	// ScopeList is the category and column browser.
	ScopeList InputScope = "list"
	// ScopeText is an active text field. Browse shortcuts stay inactive there.
	ScopeText InputScope = "text"
	// ScopeViewport is the code, diff, and evidence preview.
	ScopeViewport InputScope = "viewport"
	// ScopeSearch is the search or palette query field.
	ScopeSearch InputScope = "search"
	// ScopeFilter is the filter panel.
	ScopeFilter InputScope = "filter"
	// ScopeHelp is the read-only help modal.
	ScopeHelp InputScope = "help"
	// ScopeFormField is a single-line form control.
	ScopeFormField InputScope = "form.field"
	// ScopeFormRationale is the multiline rationale.
	ScopeFormRationale InputScope = "form.rationale"
	// ScopeFormButton is a form button.
	ScopeFormButton InputScope = "form.button"
	// ScopeFormCheck is a checkbox or radio control.
	ScopeFormCheck InputScope = "form.check"
	// ScopeConfirm is a confirmation modal.
	ScopeConfirm InputScope = "confirm"
)

// KeyContext is the priority stack for one key. Modal wins, then a text field, then the panel.
type KeyContext struct {
	Modal InputScope
	Field InputScope
	Panel InputScope
}

// BindingSpec is one key, its action, the scope it belongs to, and its help label.
type BindingSpec struct {
	Action  ActionID
	Scope   InputScope
	Help    string
	Binding key.Binding
}

// ActionAvailability says which resolved actions are blocked and why.
type ActionAvailability struct {
	Disabled map[ActionID]string
}

// Reason reports why an action is blocked.
func (a ActionAvailability) Reason(id ActionID) (string, bool) {
	if a.Disabled == nil {
		return "", false
	}
	reason, ok := a.Disabled[id]
	if !ok {
		return "", false
	}
	if reason == "" {
		reason = "unavailable"
	}
	return reason, true
}

// ResolveAction selects one action for a key. The bool is true when the event is consumed.
// A disabled action is still consumed. A text scope does not receive browse or list shortcuts.
func ResolveAction(msg tea.KeyPressMsg, scope InputScope, available ActionAvailability) (ActionID, bool) {
	if quitChord(msg) {
		return ActionQuit, true
	}
	if scope == ScopeText {
		return "", false
	}
	for _, spec := range Registry() {
		if spec.Scope != scope {
			continue
		}
		if !key.Matches(msg, spec.Binding) {
			continue
		}
		return spec.Action, true
	}
	return "", false
}

// DispatchAction applies modal, text, and panel priority and returns one action.
// A modal or non-text panel consumes keys that do not match, so they do not reach another scope.
func DispatchAction(msg tea.KeyPressMsg, ctx KeyContext, available ActionAvailability) (ActionID, bool) {
	scope := ctx.Panel
	if scope == "" {
		scope = ScopeList
	}
	if ctx.Field != "" {
		scope = ctx.Field
	}
	if ctx.Modal != "" {
		scope = ctx.Modal
	}
	id, ok := ResolveAction(msg, scope, available)
	if ok {
		return id, true
	}
	if insertsText(scope) || scope == ScopeList {
		return "", false
	}
	return "", true
}

func insertsText(scope InputScope) bool {
	switch scope {
	case ScopeText, ScopeSearch, ScopeFormField, ScopeFormRationale:
		return true
	default:
		return false
	}
}

// GuardedQuit returns the quit command when the T42 guard allows it.
// A nil guard allows the quit. A refusing guard does not force a second quit.
func GuardedQuit(guard func() bool) tea.Cmd {
	if guard != nil && !guard() {
		return nil
	}
	return tea.Quit
}

// ValidateBindings rejects two different uses of the same key inside one scope.
func ValidateBindings(bindings []BindingSpec) error {
	type owner struct {
		action ActionID
	}
	seen := map[string]owner{}
	for _, spec := range bindings {
		if spec.Scope == "" || spec.Action == "" {
			return fmt.Errorf("binding %q is missing a scope or action", spec.Help)
		}
		for _, stroke := range spec.Binding.Keys() {
			if stroke == "" {
				return fmt.Errorf("binding %s in scope %s has an empty key", spec.Action, spec.Scope)
			}
			id := string(spec.Scope) + "\x00" + stroke
			prev, ok := seen[id]
			if ok && prev.action != spec.Action {
				return fmt.Errorf("key %q in scope %s is both %s and %s", stroke, spec.Scope, prev.action, spec.Action)
			}
			if ok && prev.action == spec.Action {
				return fmt.Errorf("key %q in scope %s is registered twice for %s", stroke, spec.Scope, spec.Action)
			}
			seen[id] = owner{action: spec.Action}
		}
	}
	return nil
}

func quitChord(k tea.KeyPressMsg) bool {
	if k.Mod.Contains(tea.ModCtrl) && (k.Code == 'c' || k.Code == 'C') {
		return true
	}
	return k.Code == 3
}
