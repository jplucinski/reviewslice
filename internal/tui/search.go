package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/jedrz/changegraph/internal/review"
)

const noticeNoResults = "Brak wyników"

// ViewAnchor is the focus, scroll, and path under a search or filter overlay.
type ViewAnchor struct {
	FocusID  string
	Scroll   int
	Selected int
	Path     []string
}

// QueryHit is one search or palette result.
// Provenance is copied from the source record and stays unknown, partial, or stale when that is the source.
// Action, Shortcut, Help, Reason, and Synonyms describe a registry command. Search hits leave them empty.
type QueryHit struct {
	ID         string
	Title      string
	Symbol     string
	Provenance review.ProvenanceStatus
	Action     ActionID
	Shortcut   string
	Help       string
	Reason     string
	Synonyms   string
}

// QueryOverlay is the shared search and palette query field.
// Typed characters, including browse shortcuts, stay text. Esc restores the anchor that opened the field.
type QueryOverlay struct {
	kind       string
	text       string
	cursor     int
	catalog    []QueryHit
	visible    []QueryHit
	selected   int
	open       bool
	notice     string
	openedFrom ViewAnchor
	place      ViewAnchor
	history    int
	openedID   string
}

// OpenSearch opens a session search over semantic titles and symbols.
func OpenSearch(anchor ViewAnchor, hits []QueryHit) QueryOverlay {
	return openQuery("search", anchor, hits)
}

func openQuery(kind string, anchor ViewAnchor, hits []QueryHit) QueryOverlay {
	anchor = cloneAnchor(anchor)
	o := QueryOverlay{
		kind:       kind,
		catalog:    append([]QueryHit(nil), hits...),
		selected:   -1,
		open:       true,
		openedFrom: anchor,
		place:      cloneAnchor(anchor),
	}
	return o.refresh()
}

// Update edits the query, moves the result cursor, or closes the overlay.
func (o QueryOverlay) Update(msg tea.Msg) (QueryOverlay, tea.Cmd) {
	if !o.open {
		return o, nil
	}
	switch msg := msg.(type) {
	case tea.PasteMsg:
		return o.insert(msg.Content), nil
	case tea.PasteStartMsg, tea.PasteEndMsg, tea.KeyReleaseMsg:
		return o, nil
	case tea.KeyPressMsg:
		return o.updateKey(msg)
	default:
		return o, nil
	}
}

// Text is the current query.
func (o QueryOverlay) Text() string { return o.text }

// Cursor is the insertion point in runes.
func (o QueryOverlay) Cursor() int { return o.cursor }

// Open reports whether the overlay still has the key focus.
func (o QueryOverlay) Open() bool { return o.open }

// Notice is the status line. Empty results use "Brak wyników".
func (o QueryOverlay) Notice() string { return o.notice }

// Selected is the result index, or -1 when there is nothing to select.
func (o QueryOverlay) Selected() int { return o.selected }

// Results are the hits for the current query, in catalog order.
func (o QueryOverlay) Results() []QueryHit {
	return append([]QueryHit(nil), o.visible...)
}

// Place is the view anchor. Esc restores the anchor captured at open.
func (o QueryOverlay) Place() ViewAnchor { return cloneAnchor(o.place) }

// History is how many search result jumps have been recorded.
func (o QueryOverlay) History() int { return o.history }

// Opened is the result chosen with Enter.
func (o QueryOverlay) Opened() (QueryHit, bool) {
	if o.openedID == "" {
		return QueryHit{}, false
	}
	for _, hit := range o.catalog {
		if hit.ID == o.openedID {
			return hit, true
		}
	}
	return QueryHit{ID: o.openedID}, true
}

func (o QueryOverlay) updateKey(k tea.KeyPressMsg) (QueryOverlay, tea.Cmd) {
	action, consumed := DispatchAction(k, KeyContext{Field: ScopeSearch}, ActionAvailability{})
	if action == ActionQuit {
		return o, GuardedQuit(nil)
	}
	if consumed {
		return o.apply(action)
	}
	if k.Text != "" && !k.Mod.Contains(tea.ModCtrl) && !k.Mod.Contains(tea.ModAlt) {
		return o.insert(k.Text), nil
	}
	return o, nil
}

func (o QueryOverlay) apply(action ActionID) (QueryOverlay, tea.Cmd) {
	runes := []rune(o.text)
	switch action {
	case ActionSearchCursorLeft:
		if o.cursor > 0 {
			o.cursor--
		}
	case ActionSearchCursorRight:
		if o.cursor < len(runes) {
			o.cursor++
		}
	case ActionSearchCursorHome:
		o.cursor = 0
	case ActionSearchCursorEnd:
		o.cursor = len(runes)
	case ActionSearchDeleteBack:
		return o.delete(-1), nil
	case ActionSearchDeleteFwd:
		return o.delete(0), nil
	case ActionSearchResultPrev:
		return o.moveResult(-1), nil
	case ActionSearchResultNext:
		return o.moveResult(1), nil
	case ActionSearchOpenResult:
		return o.openResult()
	case ActionSearchClose:
		return o.close()
	}
	return o, nil
}

func (o QueryOverlay) insert(s string) QueryOverlay {
	if s == "" {
		return o
	}
	runes := []rune(o.text)
	if o.cursor < 0 {
		o.cursor = 0
	}
	if o.cursor > len(runes) {
		o.cursor = len(runes)
	}
	extra := []rune(s)
	next := make([]rune, 0, len(runes)+len(extra))
	next = append(next, runes[:o.cursor]...)
	next = append(next, extra...)
	next = append(next, runes[o.cursor:]...)
	o.text = string(next)
	o.cursor += len(extra)
	o.notice = ""
	return o.refresh()
}

func (o QueryOverlay) delete(at int) QueryOverlay {
	runes := []rune(o.text)
	idx := o.cursor + at
	if idx < 0 || idx >= len(runes) {
		return o
	}
	runes = append(runes[:idx], runes[idx+1:]...)
	o.text = string(runes)
	o.cursor = idx
	o.notice = ""
	return o.refresh()
}

func (o QueryOverlay) moveResult(delta int) QueryOverlay {
	if len(o.visible) == 0 || o.selected < 0 {
		return o
	}
	next := o.selected + delta
	if next < 0 || next >= len(o.visible) {
		return o
	}
	o.selected = next
	return o
}

func (o QueryOverlay) openResult() (QueryOverlay, tea.Cmd) {
	if o.selected < 0 || o.selected >= len(o.visible) {
		o.notice = noticeNoResults
		return o, nil
	}
	hit := o.visible[o.selected]
	if o.kind == "palette" && hit.Reason != "" {
		o.notice = hit.Reason
		return o, nil
	}
	o.openedID = hit.ID
	o.notice = ""
	o.open = false
	if o.kind == "search" {
		o.history++
		next := cloneAnchor(o.openedFrom)
		next.FocusID = hit.ID
		next.Scroll = 0
		next.Selected = 0
		next.Path = append(next.Path, hit.ID)
		o.place = next
	}
	return o, nil
}

func (o QueryOverlay) close() (QueryOverlay, tea.Cmd) {
	o.place = cloneAnchor(o.openedFrom)
	o.open = false
	o.notice = ""
	return o, nil
}

func (o QueryOverlay) refresh() QueryOverlay {
	visible := make([]QueryHit, 0, len(o.catalog))
	if o.kind == "palette" && o.text == "" {
		visible = append(visible, o.catalog...)
	} else if o.text != "" {
		for _, hit := range o.catalog {
			if hitMatches(o.text, hit) {
				visible = append(visible, hit)
			}
		}
	}
	o.visible = visible
	if len(visible) == 0 {
		o.selected = -1
		return o
	}
	if o.selected < 0 || o.selected >= len(visible) {
		o.selected = 0
	}
	return o
}

func hitMatches(query string, hit QueryHit) bool {
	q := strings.ToLower(query)
	fields := []string{hit.Title, hit.Symbol, hit.Help, hit.Shortcut, hit.Synonyms}
	for _, field := range fields {
		if field != "" && strings.Contains(strings.ToLower(field), q) {
			return true
		}
	}
	return false
}

func cloneAnchor(anchor ViewAnchor) ViewAnchor {
	anchor.Path = append([]string(nil), anchor.Path...)
	return anchor
}
