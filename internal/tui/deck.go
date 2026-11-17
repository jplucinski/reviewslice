package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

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

// DeckModel is one full-screen card. It has no scroll offset.
type DeckModel struct {
	graph  review.Graph
	blobs  map[string]walk.Blob
	formIn FormInput
	width  int
	height int
	index  int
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
		if i := walk.Find(m.cards(), m.anchor); i >= 0 {
			m.index = i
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
	switch {
	case k.Code == tea.KeyUp:
		if m.index > 0 {
			m.index--
			m.anchor = anchorOf(cards[m.index])
		}
	case k.Code == tea.KeyDown:
		if m.index+1 < len(cards) {
			m.index++
			m.anchor = anchorOf(cards[m.index])
		}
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
		}
	case k.Text == "r" || k.Code == 'r':
		m.index = len(cards) - 1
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
	cards := m.cards()
	if len(cards) == 0 {
		return tea.NewView("")
	}
	index := m.index
	if index >= len(cards) {
		index = len(cards) - 1
	}
	card := cards[index]
	if card.Kind == walk.CardDecision && m.form != nil {
		return tea.NewView(decisionText(*m.form))
	}
	if card.Kind == walk.CardHunk {
		body := card.Body
		switch m.mode {
		case "BASE":
			body = card.Path + "\n" + hunkSourceText(card.Base)
		case "HEAD":
			body = card.Path + "\n" + hunkSourceText(card.Head)
		}
		return tea.NewView(body)
	}
	return tea.NewView(card.Body)
}

func (m DeckModel) cards() []walk.Card {
	w, h := m.width, m.height
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	return walk.Deck(m.graph, m.blobs, w, h)
}

func decisionText(f Form) string {
	status := "human_review"
	switch {
	case f.On("status.accepted_risk"):
		status = "accepted_risk"
	case f.On("status.waived"):
		status = "waived"
	}
	return strings.Join([]string{
		"Uzasadnienie",
		f.Text("rationale"),
		status,
		"Zapisz",
		f.Error(),
	}, "\n")
}

func anchorOf(c walk.Card) walk.Anchor {
	return walk.Anchor{Kind: string(c.Kind), NodeID: c.NodeID, Path: c.Path, Hunk: c.Hunk, Line: c.SourceLine}
}

func hunkSourceText(diff string) string {
	var out []string
	for _, line := range strings.Split(diff, "\n") {
		if strings.HasPrefix(line, "@@") {
			continue
		}
		if line != "" && (line[0] == '+' || line[0] == '-' || line[0] == ' ') {
			line = line[1:]
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}
