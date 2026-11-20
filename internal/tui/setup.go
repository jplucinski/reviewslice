package tui

import (
	"context"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
)

// ListFunc loads model ids for the token the user currently holds.
type ListFunc func(context.Context, string) ([]string, error)

// SetupInput is the resolved token and model plus the two side effects the cards need.
type SetupInput struct {
	Ctx        context.Context
	Key        string
	Model      string
	KeyFromEnv bool
	List       ListFunc
	SaveKey    func(string) error
	SaveModel  func(string) error
}

type setupPhase int

const (
	phaseToken setupPhase = iota
	phaseLoading
	phaseModels
	phaseError
	phaseDone
)

// SetupModel is the token card, then the model card, before the review deck.
type SetupModel struct {
	in         SetupInput
	phase      setupPhase
	key        string
	model      string
	draft      string
	ids        []string
	cursor     int
	err        string
	keyFromEnv bool
}

type setupListed struct{ ids []string }
type setupFailed struct{ text string }

// NewSetup opens the token card, the model list, or a finished model when both values already exist.
func NewSetup(in SetupInput) SetupModel {
	m := SetupModel{in: in, key: in.Key, model: in.Model, keyFromEnv: in.KeyFromEnv}
	switch {
	case in.Key != "" && in.Model != "":
		m.phase = phaseDone
	case in.Key == "":
		m.phase = phaseToken
	default:
		m.phase = phaseLoading
	}
	return m
}

func (m SetupModel) Key() string         { return m.key }
func (m SetupModel) ChosenModel() string { return m.model }
func (m SetupModel) Done() bool          { return m.phase == phaseDone }

func (m SetupModel) Init() tea.Cmd {
	if m.phase == phaseLoading {
		return m.fetch()
	}
	return nil
}

func (m SetupModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case setupListed:
		if m.phase != phaseLoading {
			return m, nil
		}
		if len(msg.ids) == 0 {
			m.phase = phaseError
			m.err = "models: empty"
			return m, nil
		}
		m.ids = msg.ids
		m.cursor = 0
		m.draft = ""
		m.phase = phaseModels
		return m, nil
	case setupFailed:
		if m.phase != phaseLoading {
			return m, nil
		}
		m.phase = phaseError
		m.err = msg.text
		return m, nil
	case tea.KeyPressMsg:
		return m.onKey(msg)
	default:
		return m, nil
	}
}

func (m SetupModel) onKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if k.Code == 'c' && k.Mod.Contains(tea.ModCtrl) {
		return m.finishDone()
	}
	switch m.phase {
	case phaseToken:
		return m.onToken(k)
	case phaseLoading:
		if k.Code == tea.KeyEsc {
			return m.finishDone()
		}
		return m, nil
	case phaseModels:
		return m.onModels(k)
	case phaseError:
		return m.onError(k)
	default:
		return m, nil
	}
}

func (m SetupModel) onToken(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case k.Code == tea.KeyEnter:
		if m.draft == "" {
			return m.finishDone()
		}
		if m.in.SaveKey == nil {
			m.phase = phaseError
			m.err = "save key"
			return m, nil
		}
		if err := m.in.SaveKey(m.draft); err != nil {
			m.phase = phaseError
			m.err = err.Error()
			return m, nil
		}
		m.key = m.draft
		m.draft = ""
		if m.model != "" {
			return m.finishDone()
		}
		m.phase = phaseLoading
		return m, m.fetch()
	case k.Code == tea.KeyEsc:
		return m.finishDone()
	case k.Code == tea.KeyBackspace:
		m.draft = dropLastRune(m.draft)
		return m, nil
	default:
		m.draft = appendPrintable(m.draft, k)
		return m, nil
	}
}

func (m SetupModel) onModels(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	shown := filterIDs(m.ids, m.draft)
	switch {
	case k.Code == tea.KeyUp:
		if m.cursor > 0 {
			m.cursor--
		}
	case k.Code == tea.KeyDown:
		if m.cursor+1 < len(shown) {
			m.cursor++
		}
	case k.Code == tea.KeyEnter:
		if m.cursor < 0 || m.cursor >= len(shown) {
			return m, nil
		}
		id := shown[m.cursor]
		if m.in.SaveModel == nil {
			m.phase = phaseError
			m.err = "save model"
			return m, nil
		}
		if err := m.in.SaveModel(id); err != nil {
			m.phase = phaseError
			m.err = err.Error()
			return m, nil
		}
		m.model = id
		return m.finishDone()
	case k.Code == tea.KeyEsc:
		return m.finishDone()
	case k.Code == tea.KeyBackspace:
		m.draft = dropLastRune(m.draft)
		m.cursor = 0
	default:
		before := m.draft
		m.draft = appendPrintable(m.draft, k)
		if m.draft != before {
			m.cursor = 0
		}
	}
	return m, nil
}

func (m SetupModel) finishDone() (tea.Model, tea.Cmd) {
	m.phase = phaseDone
	return m, tea.Quit
}

func (m SetupModel) onError(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch k.Code {
	case tea.KeyEsc:
		return m.finishDone()
	case tea.KeyEnter:
		if m.keyFromEnv {
			return m, nil
		}
		m.draft = ""
		m.err = ""
		m.phase = phaseToken
	}
	return m, nil
}

func (m SetupModel) View() tea.View {
	switch m.phase {
	case phaseToken:
		return tea.NewView("Token\n" + strings.Repeat("*", utf8.RuneCountInString(m.draft)))
	case phaseLoading:
		return tea.NewView("Modele")
	case phaseModels:
		var b strings.Builder
		b.WriteString(m.draft)
		b.WriteByte('\n')
		for i, id := range filterIDs(m.ids, m.draft) {
			if i == m.cursor {
				b.WriteString("> ")
			}
			b.WriteString(id)
			b.WriteByte('\n')
		}
		return tea.NewView(b.String())
	case phaseError:
		text := m.err
		if m.keyFromEnv {
			text += "\nodrzucony został klucz ze środowiska"
		}
		return tea.NewView(text)
	default:
		return tea.NewView("")
	}
}

func (m SetupModel) fetch() tea.Cmd {
	list := m.in.List
	key := m.key
	ctx := m.in.Ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return func() tea.Msg {
		if list == nil {
			return setupFailed{text: "models: list"}
		}
		ids, err := list(ctx, key)
		if err != nil {
			return setupFailed{text: err.Error()}
		}
		return setupListed{ids: ids}
	}
}

func filterIDs(ids []string, q string) []string {
	if q == "" {
		return ids
	}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if strings.Contains(id, q) {
			out = append(out, id)
		}
	}
	return out
}

func dropLastRune(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return ""
	}
	return string(r[:len(r)-1])
}

func appendPrintable(s string, k tea.KeyPressMsg) string {
	if k.Text == "" || k.Code < 32 || k.Code == 127 {
		return s
	}
	return s + k.Text
}
