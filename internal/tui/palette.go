package tui

import "strings"

// OpenPalette opens the command query field.
// Typing, the cursor, and result selection follow the search field. Choosing a row does not move the review path.
func OpenPalette(anchor ViewAnchor, hits []QueryHit) QueryOverlay {
	return openQuery("palette", anchor, hits)
}

// paletteSynonyms are extra search words for registry actions.
// The visible label stays the registry help text.
var paletteSynonyms = map[ActionID]string{
	ActionPaletteOpen:   "commands",
	ActionHelpOpen:      "help",
	ActionSearchOpen:    "find",
	ActionJobCancelOpen: "cancel",
	ActionQuit:          "quit",
}

// PaletteEntries reads the key registry once per action.
// Each row keeps the current shortcut, the help label, and any disabled reason.
func PaletteEntries(available ActionAvailability) []QueryHit {
	seen := map[ActionID]bool{}
	out := make([]QueryHit, 0)
	for _, spec := range Registry() {
		if seen[spec.Action] {
			continue
		}
		seen[spec.Action] = true
		shortcut, help := primaryBinding(spec.Action)
		reason, _ := available.Reason(spec.Action)
		out = append(out, QueryHit{
			ID:       string(spec.Action),
			Title:    help,
			Symbol:   shortcut,
			Action:   spec.Action,
			Shortcut: shortcut,
			Help:     help,
			Reason:   reason,
			Synonyms: paletteSynonyms[spec.Action],
		})
	}
	return out
}

// OpenCommandPalette opens the registry palette. The same model is used for ":".
func OpenCommandPalette(anchor ViewAnchor, available ActionAvailability) QueryOverlay {
	return OpenPalette(anchor, PaletteEntries(available))
}

// OpenPaletteFromBar opens the palette from a command-bar button.
// Index 0 is palette.open and returns the same catalog as OpenCommandPalette.
func OpenPaletteFromBar(anchor ViewAnchor, index int, available ActionAvailability) (QueryOverlay, bool) {
	id, ok := BarPress(index)
	if !ok || id != ActionPaletteOpen {
		return QueryOverlay{}, false
	}
	return OpenCommandPalette(anchor, available), true
}

func primaryBinding(id ActionID) (shortcut, help string) {
	var fallback BindingSpec
	found := false
	for _, spec := range Registry() {
		if spec.Action != id {
			continue
		}
		if !found {
			fallback = spec
			found = true
		}
		if spec.Scope != ScopeList {
			continue
		}
		for _, stroke := range spec.Binding.Keys() {
			if strings.Contains(stroke, "alt+") || strings.Contains(stroke, "ctrl+") {
				continue
			}
			return stroke, spec.Help
		}
	}
	if !found {
		return "", ""
	}
	keys := fallback.Binding.Keys()
	if len(keys) > 0 {
		return keys[0], fallback.Help
	}
	return "", fallback.Help
}
