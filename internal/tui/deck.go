package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/walk"
)

// DeckInput is the stored graph and the blobs the deck renders.
type DeckInput struct {
	SessionID engine.SessionID
	Graph     review.Graph
	Blobs     map[string]walk.Blob
	Form      FormInput
}

// DeckModel is one full-screen card with in-card scroll.
type DeckModel struct {
	graph  review.Graph
	blobs  map[string]walk.Blob
	formIn FormInput
	width  int
	height int
	index  int
	offset int
	mode   string
	anchor walk.Anchor
	form   *Form
}

// NewDeck starts on the summary card in DIFF.
func NewDeck(in DeckInput) DeckModel {
	return DeckModel{graph: in.Graph, blobs: in.Blobs, formIn: in.Form, mode: "DIFF", width: 80, height: 24}
}

func (m DeckModel) Init() tea.Cmd { return nil }

func (m DeckModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		if msg.Width > 0 {
			m.width = msg.Width
		}
		if msg.Height > 0 {
			m.height = msg.Height
		}
		cards := m.cards()
		if i := walk.Find(cards, m.anchor); i >= 0 {
			m.index = i
		}
		card := cards[m.index]
		m.offset = clampOffset(m.offset, m.scrollLen(card), m.viewRows(card))
		if card.Kind == walk.CardHunk && m.anchor.Line > 0 {
			rows := m.hunkLines(card)
			for i, row := range rows {
				if row.Src == m.anchor.Line {
					m.offset = i
					break
				}
			}
		}
		return m, nil
	case EngineMsg:
		if m.form == nil {
			return m, nil
		}
		next, cmd := m.form.Update(msg)
		if next.Closed() {
			m.form = nil
			return m, cmd
		}
		m.form = &next
		return m, cmd
	case tea.MouseWheelMsg:
		if m.form != nil {
			return m, nil
		}
		switch msg.Button {
		case tea.MouseWheelUp:
			m = m.move(-1, false, m.cards())
		case tea.MouseWheelDown:
			m = m.move(1, false, m.cards())
		}
		return m, nil
	case tea.KeyPressMsg:
		return m.onKey(msg)
	default:
		return m, nil
	}
}

func (m DeckModel) onKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	cards := m.cards()
	if len(cards) == 0 {
		return m, nil
	}
	if m.index >= len(cards) {
		m.index = len(cards) - 1
	}
	if cards[m.index].Kind == walk.CardDecision && m.form != nil && k.Code != 'r' && k.Text != "r" {
		next, cmd := m.form.Update(k)
		if next.Closed() {
			m.form = nil
			return m, cmd
		}
		m.form = &next
		return m, cmd
	}
	if cmd := BrowseQuit(k, nil); cmd != nil {
		return m, cmd
	}
	if d, page := navDelta(k); d != 0 {
		return m.move(d, page, cards), nil
	}
	switch {
	case k.Text == "v" || k.Code == 'v':
		if cards[m.index].Kind == walk.CardHunk {
			switch m.mode {
			case "DIFF":
				m.mode = "BASE"
			case "BASE":
				m.mode = "HEAD"
			default:
				m.mode = "DIFF"
			}
			m.offset = 0
		}
	case k.Text == "r" || k.Code == 'r':
		m.index = len(cards) - 1
		m.offset = 0
		m.anchor = anchorOf(cards[m.index])
		in := m.formIn
		in.Target = "ch"
		form, err := OpenForm(ActionReviewOpen, in)
		if err == nil {
			m.form = &form
		}
	}
	return m, nil
}

func (m DeckModel) View() tea.View {
	width, height := m.width, m.height
	if width < 1 {
		width = 1
	}
	if height < 1 {
		height = 1
	}
	cards := m.cards()
	body := ""
	if len(cards) > 0 {
		index := m.index
		if index >= len(cards) {
			index = len(cards) - 1
		}
		card := cards[index]
		footer := browseFooter
		if m.form != nil {
			footer = "tab field · enter save · esc back"
		}
		n := len(cards)
		switch card.Kind {
		case walk.CardHunk:
			agent := hunkAgent(card)
			diff := card.Diff
			switch m.mode {
			case "BASE":
				diff = card.Base
			case "HEAD":
				diff = card.Head
			}
			rows := hunkRows(diff, m.mode)
			if diff == "no diff" {
				rows = nil
			}
			body = hunkFrame(card.Path, index+1, n, card.Hunk, agent, m.mode, footer, rows, m.offset, width, height)
		case walk.CardDecision:
			var scroll []string
			if m.form != nil {
				scroll = decisionScrollLines(*m.form, width)
			}
			body = pageFrameScroll(string(card.Kind), card.Title, scroll, m.offset, footer, index+1, n, width, height)
		default:
			title, paragraph, facts, extra := pageParts(card, m.form)
			var scroll []string
			if paragraph != "" && paragraph != title {
				for _, line := range strings.Split(paragraph, "\n") {
					scroll = append(scroll, clipLine(line, width))
				}
			}
			for _, f := range facts {
				scroll = append(scroll, clipLine(f[0]+"  "+f[1], width))
			}
			if extra != "" {
				for _, line := range strings.Split(extra, "\n") {
					scroll = append(scroll, clipLine(line, width))
				}
			}
			kind := string(card.Kind)
			if card.Kind == walk.CardError {
				kind = "error"
			}
			body = pageFrameScroll(kind, title, scroll, m.offset, footer, index+1, n, width, height)
		}
	} else {
		body = pageFrame("error", "", "", nil, "", browseFooter, 0, 0, width, height)
	}
	view := tea.NewView(body)
	view.AltScreen = true
	view.MouseMode = tea.MouseModeCellMotion
	return view
}

func (m DeckModel) cards() []walk.Card {
	w, h := m.width, m.height
	if w < 1 {
		w = 1
	}
	if h < 2 {
		h = 2
	}
	return walk.Deck(m.graph, m.blobs, w, h-1)
}

func (m DeckModel) move(delta int, page bool, cards []walk.Card) DeckModel {
	if len(cards) == 0 || delta == 0 {
		return m
	}
	if m.index >= len(cards) {
		m.index = len(cards) - 1
	}
	card := cards[m.index]
	rows := m.viewRows(card)
	step := 1
	if page {
		step = rows
		if step < 1 {
			step = 1
		}
	}
	moveBy := step
	if delta < 0 {
		moveBy = -step
	}
	max := m.scrollLen(card) - rows
	if max < 0 {
		max = 0
	}
	next := m.offset + moveBy
	if next < 0 && m.offset == 0 {
		if m.index > 0 {
			m.index--
			m.offset = 0
			m.anchor = anchorOf(cards[m.index])
			prev := cards[m.index]
			prevRows := m.viewRows(prev)
			prevMax := m.scrollLen(prev) - prevRows
			if prevMax < 0 {
				prevMax = 0
			}
			m.offset = prevMax
		}
		return m
	}
	if next > max && m.offset >= max {
		if m.index < len(cards)-1 {
			m.index++
			m.offset = 0
			m.anchor = anchorOf(cards[m.index])
			m.openDecisionFormIfNeeded(cards)
		}
		return m
	}
	m.offset = clampOffset(next, m.scrollLen(card), rows)
	if card.Kind == walk.CardHunk {
		hrows := m.hunkLines(card)
		if m.offset >= 0 && m.offset < len(hrows) && hrows[m.offset].Src > 0 {
			m.anchor.Line = hrows[m.offset].Src
		}
	}
	return m
}

func clampOffset(off, length, window int) int {
	max := length - window
	if max < 0 {
		max = 0
	}
	if off < 0 {
		return 0
	}
	if off > max {
		return max
	}
	return off
}

func (m DeckModel) viewRows(card walk.Card) int {
	if card.Kind != walk.CardHunk {
		rows := m.bodyRows(card)
		titleLines := len(clipLines(card.Title, 2, m.width))
		if titleLines < 1 {
			titleLines = 1
		}
		vis := rows - 1 - titleLines
		if vis < 1 {
			vis = 1
		}
		return vis
	}
	return m.bodyRows(card)
}

func (m DeckModel) bodyRows(card walk.Card) int {
	h := m.height
	if h < 1 {
		h = 1
	}
	if card.Kind == walk.CardHunk {
		rows := h - 3
		if rows < 1 {
			rows = 1
		}
		return rows
	}
	rows := h - 2
	if rows < 1 {
		rows = 1
	}
	return rows
}

func (m DeckModel) scrollLen(card walk.Card) int {
	if card.Kind == walk.CardDecision && m.form != nil {
		scroll := decisionScrollLines(*m.form, m.width)
		if len(scroll) < 1 {
			return 1
		}
		return len(scroll)
	}
	if card.Kind == walk.CardHunk {
		diff := card.Diff
		switch m.mode {
		case "BASE":
			diff = card.Base
		case "HEAD":
			diff = card.Head
		}
		if diff == "no diff" {
			return 1
		}
		return len(m.hunkLines(card))
	}
	_, paragraph, facts, extra := pageParts(card, m.form)
	var n int
	if paragraph != "" {
		n += len(strings.Split(paragraph, "\n"))
	}
	n += len(facts)
	if extra != "" {
		n += len(strings.Split(extra, "\n"))
	}
	if n < 1 {
		n = 1
	}
	return n
}

func (m DeckModel) hunkLines(card walk.Card) []hunkRow {
	diff := card.Diff
	if card.Diff == "no diff" {
		return nil
	}
	switch m.mode {
	case "BASE":
		diff = card.Base
	case "HEAD":
		diff = card.Head
	}
	return hunkRows(diff, m.mode)
}

func navDelta(k tea.KeyPressMsg) (int, bool) {
	switch k.Code {
	case tea.KeyPgUp:
		return -1, true
	case tea.KeyPgDown, tea.KeySpace:
		return 1, true
	}
	switch k.String() {
	case "pgup":
		return -1, true
	case "pgdown", "space":
		return 1, true
	}
	switch k.Code {
	case tea.KeyUp:
		return -1, false
	case tea.KeyDown, tea.KeyEnter:
		return 1, false
	}
	switch k.String() {
	case "up", "k":
		return -1, false
	case "down", "j", "enter":
		return 1, false
	}
	return 0, false
}

func pageParts(card walk.Card, form *Form) (title, paragraph string, facts [][2]string, extra string) {
	title = card.Title
	switch card.Kind {
	case walk.CardSummary:
		lines := strings.Split(card.Body, "\n")
		if len(lines) >= 2 {
			paragraph = lines[1]
		}
		if len(lines) >= 6 {
			facts = [][2]string{
				{"files", lines[2]},
				{"base", lines[3]},
				{"head", lines[4]},
				{"author", lines[5]},
			}
		}
	case walk.CardRisk, walk.CardQuestion:
		lines := strings.Split(card.Body, "\n")
		if len(lines) >= 2 {
			paragraph = strings.Join(lines[1:], "\n")
		}
	case walk.CardError:
		paragraph = card.Body
	default:
		paragraph = card.Body
	}
	return title, paragraph, facts, extra
}

func hunkAgent(card walk.Card) string {
	lines := strings.Split(card.Body, "\n")
	if len(lines) >= 3 {
		return lines[2]
	}
	return ""
}

func decisionScrollLines(f Form, width int) []string {
	rev := lipgloss.NewStyle().Reverse(true)
	focus := f.FocusID()
	var scroll []string
	add := func(line string, id string) {
		if id != "" && id == focus {
			line = clipStyled(rev.Render(line), width)
		} else {
			line = clipLine(line, width)
		}
		scroll = append(scroll, line)
	}
	for _, c := range f.controls {
		switch c.kind {
		case kindReadOnly:
			add(c.label, "")
			add(c.text, "")
		case kindRadio:
			mark := "○"
			if c.on {
				mark = "●"
			}
			add(mark+" "+c.label, c.id)
		case kindCheck:
			mark := "○"
			if c.on {
				mark = "●"
			}
			add(mark+" "+c.label, c.id)
		case kindText:
			add(c.label, "")
			add(f.Text(c.id), c.id)
		case kindButton:
			add(c.label, c.id)
		}
	}
	if err := f.Error(); err != "" {
		scroll = append(scroll, clipLine(err, width))
	}
	return scroll
}

func anchorOf(c walk.Card) walk.Anchor {
	return walk.Anchor{Kind: string(c.Kind), NodeID: c.NodeID, Path: c.Path, Hunk: c.Hunk, Line: c.SourceLine}
}

func (m *DeckModel) openDecisionFormIfNeeded(cards []walk.Card) {
	if m.form != nil || m.index < 0 || m.index >= len(cards) {
		return
	}
	if cards[m.index].Kind != walk.CardDecision {
		return
	}
	in := m.formIn
	in.Target = "ch"
	form, err := OpenForm(ActionReviewOpen, in)
	if err != nil {
		return
	}
	m.form = &form
	scroll := decisionScrollLines(form, m.width)
	for i, line := range scroll {
		if strings.TrimSpace(stripANSI(line)) == "Rationale" {
			rows := m.viewRows(cards[m.index])
			if i >= rows {
				m.offset = i - rows + 1
			} else {
				m.offset = 0
			}
			break
		}
	}
}