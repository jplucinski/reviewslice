package tui

import "charm.land/bubbles/v2/key"

// Registry is the single browse and list binding table.
func Registry() []BindingSpec {
	return []BindingSpec{
		bind(ActionPaletteOpen, ScopeList, ":", "Polecenia"),
		bind(ActionHelpOpen, ScopeList, "?", "Pomoc"),
		bind(ActionSearchOpen, ScopeList, "/", "Szukaj"),
		bind(ActionFilterOpen, ScopeList, "f", "Filtry"),
		bind(ActionHistoryBack, ScopeList, "[", "Historia wstecz"),
		bind(ActionHistoryForward, ScopeList, "]", "Historia do przodu"),
		bind(ActionHistoryBack, ScopeList, "alt+left", "Historia wstecz"),
		bind(ActionHistoryForward, ScopeList, "alt+right", "Historia do przodu"),
		bind(ActionReviewOpen, ScopeList, "r", "Decyzja"),
		bind(ActionWaiverOpen, ScopeList, "w", "Waiver"),
		bind(ActionAnalysisOpen, ScopeList, "a", "Analiza"),
		bind(ActionFeedbackOpen, ScopeList, "b", "Uwagi"),
		bind(ActionJobCancelOpen, ScopeList, "x", "Anuluj zadanie"),
		bind(ActionQuit, ScopeList, "q", "Wyjdź"),
		bind(ActionQuit, ScopeList, "ctrl+c", "Wyjdź"),
		bind(ActionListPrevious, ScopeList, "up", "Poprzedni"),
		bind(ActionListNext, ScopeList, "down", "Następny"),
		bind(ActionListFirst, ScopeList, "home", "Początek"),
		bind(ActionListLast, ScopeList, "end", "Koniec"),
		bind(ActionListPageUp, ScopeList, "pgup", "Strona w górę"),
		bind(ActionListPageDown, ScopeList, "pgdown", "Strona w dół"),
		bind(ActionNavigationOpen, ScopeList, "right", "Otwórz"),
		bind(ActionNavigationOpen, ScopeList, "enter", "Otwórz"),
		bind(ActionNavigationParent, ScopeList, "left", "Rodzic"),
		bind(ActionNavigationParent, ScopeList, "backspace", "Rodzic"),
		bind(ActionFocusNext, ScopeList, "tab", "Następny panel"),
		bind(ActionFocusPrevious, ScopeList, "shift+tab", "Poprzedni panel"),
		bind(ActionNavigationDismiss, ScopeList, "esc", "Zamknij podgląd"),
	}
}

func bind(action ActionID, scope InputScope, stroke, help string) BindingSpec {
	return BindingSpec{
		Action:  action,
		Scope:   scope,
		Help:    help,
		Binding: key.NewBinding(key.WithKeys(stroke), key.WithHelp(stroke, help)),
	}
}
