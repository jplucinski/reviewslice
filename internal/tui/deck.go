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
		if card.Kind == walk.CardHunk {
			_, rowAt, rows := m.hunkDisplay(card)
			matched := false
			for i, ri := range rowAt {
				row := rows[ri]
				if row.Src == m.anchor.Line && row.Side == m.anchor.LineSide {
					m.offset = i
					matched = true
					break
				}
			}
			if !matched {
				m.syncAnchorFromHunkOffset(card, m.offset)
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
		if next.Error() != "" {
			m.ensureDecisionErrorVisible()
		}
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
		if k.Code == tea.KeyEsc {
			m.form = nil
			m.offset = 0
			return m, nil
		}
		next, cmd := m.form.Update(k)
		if next.Closed() {
			m.form = nil
			m.offset = 0
			return m, cmd
		}
		m.form = &next
		if next.ConfirmQuestion() != "" {
			m.ensureDecisionConfirmVisible()
		} else if k.Code == tea.KeyTab {
			m.ensureDecisionFormFocusVisible()
		}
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
			m.syncAnchorFromHunkOffset(cards[m.index], 0)
		}
	case k.Text == "r" || k.Code == 'r':
		m.index = len(cards) - 1
		m.offset = 0
		m.anchor = anchorOf(cards[m.index], m.mode)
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
			var rows []hunkRow
			if card.Diff == "no diff" {
				rows = nil
			} else {
				diff := card.Diff
				switch m.mode {
				case "BASE":
					diff = card.Base
				case "HEAD":
					diff = card.Head
				}
				rows = hunkRows(diff, m.mode)
			}
			body = hunkFrame(card.Path, index+1, n, card.Hunk, agent, m.mode, footer, rows, m.offset, width, height)
		case walk.CardDecision:
			scroll := m.decisionScroll(width)
			body = paintPageFrame(string(card.Kind), card.Title, scroll, m.offset, footer, index+1, n, width, height)
		default:
			title, paragraph, facts, extra := pageParts(card)
			scroll := pageScrollContent(paragraph, title, facts, extra, width)
			kind := string(card.Kind)
			if card.Kind == walk.CardError {
				kind = "error"
			}
			body = paintPageFrame(kind, title, scroll, m.offset, footer, index+1, n, width, height)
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
			prev := cards[m.index]
			m.anchor = anchorOf(prev, m.mode)
			if prev.Kind == walk.CardHunk {
				m.syncAnchorFromHunkOffset(prev, m.offset)
			}
		}
		return m
	}
	if next > max && m.offset >= max {
		if m.index < len(cards)-1 {
			m.index++
			m.offset = 0
			nextCard := cards[m.index]
			m.anchor = anchorOf(nextCard, m.mode)
			if nextCard.Kind == walk.CardHunk {
				m.syncAnchorFromHunkOffset(nextCard, m.offset)
			}
		}
		return m
	}
	m.offset = clampOffset(next, m.scrollLen(card), rows)
	if card.Kind == walk.CardHunk {
		m.syncAnchorFromHunkOffset(card, m.offset)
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
	if card.Kind == walk.CardHunk {
		return m.bodyRows(card)
	}
	bodySlots := m.bodyRows(card)
	titleRows := len(titleDisplayLines(card.Title, m.width))
	vis := bodySlots - 1 - titleRows
	if vis < 1 {
		vis = 1
	}
	return vis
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
	switch card.Kind {
	case walk.CardDecision:
		return len(m.decisionScroll(m.width))
	case walk.CardHunk:
		if card.Diff == "no diff" {
			return 1
		}
		display, _, _ := m.hunkDisplay(card)
		if len(display) == 0 {
			return 1
		}
		return len(display)
	default:
		title, paragraph, facts, extra := pageParts(card)
		scroll := pageScrollContent(paragraph, title, facts, extra, m.width)
		if len(scroll) < 1 {
			return 1
		}
		return len(scroll)
	}
}

func (m DeckModel) hunkLines(card walk.Card) []hunkRow {
	if card.Diff == "no diff" {
		return nil
	}
	diff := card.Diff
	switch m.mode {
	case "BASE":
		diff = card.Base
	case "HEAD":
		diff = card.Head
	}
	return hunkRows(diff, m.mode)
}

func (m DeckModel) hunkDisplay(card walk.Card) (display []string, rowAt []int, rows []hunkRow) {
	rows = m.hunkLines(card)
	display, rowAt = hunkDisplayLines(rows, m.mode, m.width)
	return display, rowAt, rows
}

func (m *DeckModel) syncAnchorFromHunkOffset(card walk.Card, displayOffset int) {
	_, rowAt, rows := m.hunkDisplay(card)
	if displayOffset < 0 || displayOffset >= len(rowAt) {
		return
	}
	row := rows[rowAt[displayOffset]]
	m.anchor.Line = row.Src
	m.anchor.LineSide = row.Side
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

func pageParts(card walk.Card) (title, paragraph string, facts [][2]string, extra string) {
	title = card.Title
	switch card.Kind {
	case walk.CardSummary:
		lines := strings.Split(card.Body, "\n")
		if len(lines) >= 5 {
			n := len(lines)
			facts = [][2]string{
				{"files", lines[n-4]},
				{"base", lines[n-3]},
				{"head", lines[n-2]},
				{"author", lines[n-1]},
			}
			if n > 5 {
				paragraph = strings.Join(lines[1:n-4], "\n")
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

func (m DeckModel) decisionScroll(width int) []string {
	if m.form != nil {
		return decisionFormDisplay(*m.form, width)
	}
	return decisionPageDisplay(m.formIn, width)
}

func decisionPageDisplay(in FormInput, width int) []string {
	var plain []string
	plain = append(plain, "target", string(in.Target))
	plain = append(plain, "snapshot", snapshotText(in.Snapshot))
	plain = append(plain, "● human_review", "○ accepted_risk")
	for _, id := range in.Obligations {
		plain = append(plain, "○ "+string(id))
	}
	plain = append(plain, "Rationale", "", "Save", "Cancel")
	return flattenWrap(plain, width)
}

func decisionFormDisplay(f Form, width int) []string {
	rev := lipgloss.NewStyle().Reverse(true)
	focus := f.FocusID()
	var out []string
	add := func(line, id string) {
		parts := wrapMultiline(line, width)
		if id != "" && id == focus {
			for _, part := range parts {
				out = append(out, rev.Render(part))
			}
			return
		}
		out = append(out, parts...)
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
		out = append(out, wrapMultiline(err, width)...)
	}
	if f.confirm != nil {
		out = append(out, wrapMultiline(f.confirm.question, width)...)
		for i, opt := range f.confirm.options {
			line := opt
			if i == f.confirm.focus {
				line = rev.Render(line)
			}
			out = append(out, flattenWrap([]string{line}, width)...)
		}
	}
	return out
}

func (m *DeckModel) ensureDecisionFormFocusVisible() {
	if m.form == nil {
		return
	}
	if line := decisionFormFocusLine(*m.form, m.width); line >= 0 {
		m.scrollDecisionLine(line)
	}
}

func (m *DeckModel) ensureDecisionErrorVisible() {
	if m.form == nil {
		return
	}
	if line := decisionFormErrorLine(*m.form, m.width); line >= 0 {
		m.scrollDecisionLine(line)
	}
}

func (m *DeckModel) ensureDecisionConfirmVisible() {
	if m.form == nil {
		return
	}
	if line := decisionFormConfirmLine(*m.form, m.width); line >= 0 {
		m.scrollDecisionLine(line)
	}
}

func (m *DeckModel) scrollDecisionLine(line int) {
	var card walk.Card
	cards := m.cards()
	if m.index >= 0 && m.index < len(cards) {
		card = cards[m.index]
	} else {
		card = walk.Card{Kind: walk.CardDecision}
	}
	rows := m.viewRows(card)
	scroll := len(m.decisionScroll(m.width))
	if line < m.offset {
		m.offset = line
	} else if line >= m.offset+rows {
		m.offset = line - rows + 1
	}
	m.offset = clampOffset(m.offset, scroll, rows)
}

func decisionFormErrorLine(f Form, width int) int {
	display := decisionFormDisplay(f, width)
	if f.Error() == "" || len(display) == 0 {
		return -1
	}
	return len(display) - 1
}

func decisionFormConfirmLine(f Form, width int) int {
	if f.ConfirmQuestion() == "" {
		return -1
	}
	display := decisionFormDisplay(f, width)
	if len(display) == 0 {
		return -1
	}
	return len(display) - 1
}

func decisionFormFocusLine(f Form, width int) int {
	focus := f.FocusID()
	line := 0
	advance := func(parts int) {
		line += parts
	}
	for _, c := range f.controls {
		switch c.kind {
		case kindReadOnly:
			advance(len(flattenWrap([]string{c.label}, width)))
			advance(len(flattenWrap([]string{c.text}, width)))
		case kindRadio, kindCheck:
			mark := "○"
			if c.on {
				mark = "●"
			}
			if c.id == focus {
				return line
			}
			advance(len(flattenWrap([]string{mark + " " + c.label}, width)))
		case kindText:
			advance(len(wrapMultiline(c.label, width)))
			if c.id == focus {
				return line
			}
			advance(len(wrapMultiline(f.Text(c.id), width)))
		case kindButton:
			if c.id == focus {
				return line
			}
			advance(len(flattenWrap([]string{c.label}, width)))
		}
	}
	return -1
}

func anchorOf(c walk.Card, mode string) walk.Anchor {
	a := walk.Anchor{Kind: string(c.Kind), NodeID: c.NodeID, Path: c.Path, Hunk: c.Hunk, Line: c.SourceLine}
	if c.Kind != walk.CardHunk {
		return a
	}
	switch mode {
	case "HEAD":
		a.LineSide = "new"
	case "BASE":
		a.LineSide = "old"
	}
	return a
}
