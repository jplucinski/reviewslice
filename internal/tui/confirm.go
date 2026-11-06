package tui

type confirmKind int

const (
	confirmDiscard confirmKind = iota
	confirmUnknown
	confirmQuit
)

// confirmPrompt asks before a dirty form is discarded or the TUI exits.
// The default focus is Wróć, and letter shortcuts do not choose a button.
type confirmPrompt struct {
	kind     confirmKind
	question string
	options  []string
	focus    int
}

func discardPrompt() *confirmPrompt {
	return &confirmPrompt{
		kind:     confirmDiscard,
		question: "Odrzucić zmiany?",
		options:  []string{"Wróć", "Odrzuć"},
	}
}

func quitPrompt() *confirmPrompt {
	return &confirmPrompt{
		kind:     confirmQuit,
		question: "Odrzucić zmiany i wyjść?",
		options:  []string{"Wróć", "Wyjdź"},
	}
}

func unknownPrompt() *confirmPrompt {
	return &confirmPrompt{
		kind:     confirmUnknown,
		question: errUnknownResult.Error(),
		options:  []string{"Wyjdź i sprawdź po powrocie", "Sprawdź status"},
	}
}

func (c confirmPrompt) label() string {
	if c.focus < 0 || c.focus >= len(c.options) {
		return ""
	}
	return c.options[c.focus]
}
