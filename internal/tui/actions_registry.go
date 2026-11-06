package tui

import "charm.land/bubbles/v2/key"

// Registry is the single binding table for browse, list, viewport, search, filter, help, form, and confirm.
func Registry() []BindingSpec {
	browse := []BindingSpec{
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
	}
	list := []BindingSpec{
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
	viewport := []BindingSpec{
		bind(ActionViewportLineUp, ScopeViewport, "up", "Linia w górę"),
		bind(ActionViewportLineDown, ScopeViewport, "down", "Linia w dół"),
		bind(ActionViewportLeft, ScopeViewport, "left", "W lewo"),
		bind(ActionViewportRight, ScopeViewport, "right", "W prawo"),
		bind(ActionViewportPageUp, ScopeViewport, "pgup", "Strona w górę"),
		bind(ActionViewportPageDown, ScopeViewport, "pgdown", "Strona w dół"),
		bind(ActionViewportTop, ScopeViewport, "home", "Początek"),
		bind(ActionViewportBottom, ScopeViewport, "end", "Koniec"),
		bind(ActionEvidenceModeNext, ScopeViewport, "v", "Tryb dowodu"),
		bind(ActionEvidenceReturn, ScopeViewport, "esc", "Wróć do kolumny"),
		bind(ActionFocusNext, ScopeViewport, "tab", "Następny panel"),
		bind(ActionFocusPrevious, ScopeViewport, "shift+tab", "Poprzedni panel"),
	}
	search := []BindingSpec{
		bind(ActionSearchCursorLeft, ScopeSearch, "left", "Kursor w lewo"),
		bind(ActionSearchCursorRight, ScopeSearch, "right", "Kursor w prawo"),
		bind(ActionSearchCursorHome, ScopeSearch, "home", "Początek pola"),
		bind(ActionSearchCursorEnd, ScopeSearch, "end", "Koniec pola"),
		bind(ActionSearchDeleteBack, ScopeSearch, "backspace", "Usuń znak"),
		bind(ActionSearchDeleteFwd, ScopeSearch, "delete", "Usuń znak"),
		bind(ActionSearchResultPrev, ScopeSearch, "up", "Poprzedni wynik"),
		bind(ActionSearchResultNext, ScopeSearch, "down", "Następny wynik"),
		bind(ActionSearchOpenResult, ScopeSearch, "enter", "Otwórz wynik"),
		bind(ActionSearchClose, ScopeSearch, "esc", "Zamknij"),
	}
	filter := []BindingSpec{
		bind(ActionFilterNext, ScopeFilter, "tab", "Następna kontrolka"),
		bind(ActionFilterPrevious, ScopeFilter, "shift+tab", "Poprzednia kontrolka"),
		bind(ActionFilterToggle, ScopeFilter, "space", "Przełącz"),
		bind(ActionFilterOptionPrev, ScopeFilter, "up", "Poprzednia opcja"),
		bind(ActionFilterOptionNext, ScopeFilter, "down", "Następna opcja"),
		bind(ActionFilterActivate, ScopeFilter, "enter", "Zastosuj"),
		bind(ActionFilterCancel, ScopeFilter, "esc", "Porzuć"),
	}
	help := []BindingSpec{
		bind(ActionHelpLineUp, ScopeHelp, "up", "Linia w górę"),
		bind(ActionHelpLineDown, ScopeHelp, "down", "Linia w dół"),
		bind(ActionHelpPageUp, ScopeHelp, "pgup", "Strona w górę"),
		bind(ActionHelpPageDown, ScopeHelp, "pgdown", "Strona w dół"),
		bind(ActionHelpClose, ScopeHelp, "esc", "Zamknij"),
	}
	formMove := []BindingSpec{
		bind(ActionFormNext, ScopeFormField, "tab", "Następna kontrolka"),
		bind(ActionFormPrevious, ScopeFormField, "shift+tab", "Poprzednia kontrolka"),
		bind(ActionFormNext, ScopeFormField, "enter", "Następna kontrolka"),
		bind(ActionFormCancel, ScopeFormField, "esc", "Anuluj"),
		bind(ActionFormNext, ScopeFormRationale, "tab", "Następna kontrolka"),
		bind(ActionFormPrevious, ScopeFormRationale, "shift+tab", "Poprzednia kontrolka"),
		bind(ActionFormNewline, ScopeFormRationale, "enter", "Nowa linia"),
		bind(ActionFormCancel, ScopeFormRationale, "esc", "Anuluj"),
		bind(ActionFormNext, ScopeFormButton, "tab", "Następna kontrolka"),
		bind(ActionFormPrevious, ScopeFormButton, "shift+tab", "Poprzednia kontrolka"),
		bind(ActionFormActivate, ScopeFormButton, "enter", "Aktywuj"),
		bind(ActionFormCancel, ScopeFormButton, "esc", "Anuluj"),
		bind(ActionFormNext, ScopeFormCheck, "tab", "Następna kontrolka"),
		bind(ActionFormPrevious, ScopeFormCheck, "shift+tab", "Poprzednia kontrolka"),
		bind(ActionFormToggle, ScopeFormCheck, "space", "Przełącz"),
		bind(ActionFormCancel, ScopeFormCheck, "esc", "Anuluj"),
	}
	confirm := []BindingSpec{
		bind(ActionConfirmPrevious, ScopeConfirm, "left", "Wróć"),
		bind(ActionConfirmPrevious, ScopeConfirm, "shift+tab", "Wróć"),
		bind(ActionConfirmNext, ScopeConfirm, "right", "Dalej"),
		bind(ActionConfirmNext, ScopeConfirm, "tab", "Dalej"),
		bind(ActionConfirmActivate, ScopeConfirm, "enter", "Wykonaj"),
		bind(ActionConfirmBack, ScopeConfirm, "esc", "Wróć"),
	}
	out := append([]BindingSpec{}, browse...)
	for _, spec := range browse {
		if spec.Action == ActionQuit && len(spec.Binding.Keys()) == 1 && spec.Binding.Keys()[0] == "ctrl+c" {
			continue
		}
		copied := spec
		copied.Scope = ScopeViewport
		out = append(out, copied)
	}
	out = append(out, list...)
	out = append(out, viewport...)
	out = append(out, search...)
	out = append(out, filter...)
	out = append(out, help...)
	out = append(out, formMove...)
	out = append(out, confirm...)
	return out
}

func bind(action ActionID, scope InputScope, stroke, help string) BindingSpec {
	return BindingSpec{
		Action:  action,
		Scope:   scope,
		Help:    help,
		Binding: key.NewBinding(key.WithKeys(stroke), key.WithHelp(stroke, help)),
	}
}
