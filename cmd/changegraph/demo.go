package main

import (
	"context"
	"errors"

	tea "charm.land/bubbletea/v2"
	"github.com/jedrz/changegraph/internal/cli"
	"github.com/jedrz/changegraph/internal/engine"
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
	screen := tui.NewReview(g, blobs).WithDecision(tui.FormInput{
		Ctx:       context.Background(),
		SessionID: "demo",
		ActorID:   "local-human",
		Target:    "ch",
		Snapshot:  g.Snapshot,
		Version:   1,
		Commands:  demoCommands{},
	})
	program := tea.NewProgram(screen)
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

type demoCommands struct{}

func (demoCommands) RecordDecision(context.Context, engine.DecisionCommand, engine.Actor) (engine.CommandResult, error) {
	return engine.CommandResult{}, errors.New("demo does not store a decision")
}

func (demoCommands) RecordFeedback(context.Context, engine.FeedbackCommand, engine.Actor) (engine.CommandResult, error) {
	return engine.CommandResult{}, nil
}

func (demoCommands) RequestAnalysis(context.Context, engine.RequestAnalysisCommand) (engine.JobRef, error) {
	return engine.JobRef{}, nil
}

func (demoCommands) LoadSession(context.Context, engine.SessionID) (engine.SessionAggregate, error) {
	return engine.SessionAggregate{}, nil
}
