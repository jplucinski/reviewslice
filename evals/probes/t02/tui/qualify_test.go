package tui_test

import (
	"io"
	"testing"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

type quitModel struct{}

func (quitModel) Init() tea.Cmd { return tea.Quit }

func (quitModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	return quitModel{}, tea.Quit
}

func (quitModel) View() tea.View {
	return tea.NewView(lipgloss.NewStyle().Render("ok"))
}

func TestBubbleTeaV2HeadlessRun(t *testing.T) {
	_ = viewport.New(viewport.WithWidth(10), viewport.WithHeight(3))
	p := tea.NewProgram(quitModel{}, tea.WithInput(nil), tea.WithOutput(io.Discard))
	if _, err := p.Run(); err != nil {
		t.Fatalf("bubbletea program: %v", err)
	}
}
