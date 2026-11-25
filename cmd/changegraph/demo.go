package main

import (
	tea "charm.land/bubbletea/v2"
	"github.com/jedrz/changegraph/internal/cli"
	"github.com/jedrz/changegraph/internal/tui"
	"github.com/jedrz/changegraph/internal/walk"
	"github.com/spf13/cobra"
)

func demoCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "demo",
		Short: "Open the prepared review screen",
		RunE:  runDemo,
	}
}

func runDemo(_ *cobra.Command, _ []string) error {
	g, blobs := walk.DemoReview()
	program := tea.NewProgram(tui.NewReview(g, blobs))
	if _, err := program.Run(); err != nil {
		return &cli.Error{
			Exit:            cli.ExitFailed,
			Code:            "TUI",
			Description:     err.Error(),
			SuggestedAction: "run demo in a terminal",
		}
	}
	return nil
}
