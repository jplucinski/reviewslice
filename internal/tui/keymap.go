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
)

// InputScope is the surface that owns the current key.
type InputScope string

const (
	// ScopeList is the category and column browser.
	ScopeList InputScope = "list"
	// ScopeText is an active text field. Browse shortcuts stay inactive there.
	ScopeText InputScope = "text"
)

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
