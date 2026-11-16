package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jedrz/changegraph/internal/adapters/sqlite"
	"github.com/jedrz/changegraph/internal/analysis"
	"github.com/jedrz/changegraph/internal/cli"
	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/tui"
	"github.com/jedrz/changegraph/internal/walk"
	"github.com/spf13/cobra"
)

const cliSessionFile = "cli-session.json"

func tuiCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "tui",
		Short: "Open the review screen for the stored session",
		RunE:  runTUI,
	}
	cmd.Flags().String("base", "", "base revision; default is the parent of HEAD")
	cmd.Flags().String("head", "", "head revision; default is HEAD")
	return cmd
}

func agentCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "agent",
		Short: "Author the review DSL for the stored session and install it",
		RunE:  runAgent,
	}
	cmd.Flags().String("base", "", "base revision; default is the parent of HEAD")
	cmd.Flags().String("head", "", "head revision; default is HEAD")
	return cmd
}

func runTUI(cmd *cobra.Command, _ []string) error {
	ctx := commandContext(cmd)
	dir, err := reviewStateDir(cmd)
	if err != nil {
		return err
	}
	sessionID, err := storedSessionID(dir)
	if err != nil {
		return err
	}
	repo, base, head, err := reviewRange(cmd)
	if err != nil {
		return err
	}
	if _, err := runAuthorReview(ctx, repo, dir, sessionID, base, head); err != nil {
		return err
	}
	client, err := connectWorker(ctx, dir)
	if err != nil {
		return workerError(err)
	}
	program := tea.NewProgram(tui.New(engine.SessionID(sessionID), tui.NewViewClient(client)))
	if _, err := program.Run(); err != nil {
		return &cli.Error{
			Exit:            cli.ExitFailed,
			Code:            "TUI",
			Description:     err.Error(),
			SuggestedAction: "run tui in a terminal",
		}
	}
	return nil
}

func runAgent(cmd *cobra.Command, _ []string) error {
	ctx := commandContext(cmd)
	dir, err := reviewStateDir(cmd)
	if err != nil {
		return err
	}
	sessionID, err := storedSessionID(dir)
	if err != nil {
		return err
	}
	repo, base, head, err := reviewRange(cmd)
	if err != nil {
		return err
	}
	result, err := runAuthorReview(ctx, repo, dir, sessionID, base, head)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(cmd.OutOrStdout())
	enc.SetEscapeHTML(false)
	if err := enc.Encode(result); err != nil {
		return &cli.Error{
			Exit:            cli.ExitFailed,
			Code:            "OUTPUT",
			Description:     "agent review could not be written",
			SuggestedAction: "retry agent",
		}
	}
	return nil
}

func reviewRange(cmd *cobra.Command) (string, string, string, error) {
	repo, err := cmd.Flags().GetString("repo")
	if err != nil {
		return "", "", "", err
	}
	base, err := cmd.Flags().GetString("base")
	if err != nil {
		return "", "", "", err
	}
	head, err := cmd.Flags().GetString("head")
	if err != nil {
		return "", "", "", err
	}
	return repo, base, head, nil
}

func commandContext(cmd *cobra.Command) context.Context {
	ctx := cmd.Context()
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

func reviewStateDir(cmd *cobra.Command) (string, error) {
	dir, err := mcpStateDir(cmd)
	if err != nil {
		return "", &cli.Error{
			Exit:            cli.ExitFailed,
			Code:            "STATE",
			Description:     err.Error(),
			SuggestedAction: "pass a usable --state-dir or --repo",
		}
	}
	return dir, nil
}

func storedSessionID(dir string) (string, error) {
	body, err := os.ReadFile(filepath.Join(dir, cliSessionFile))
	if err != nil {
		return "", &cli.Error{
			Exit:            cli.ExitFailed,
			Code:            "SESSION_NOT_FOUND",
			Description:     "no local session",
			SuggestedAction: "run changegraph analyze",
		}
	}
	var saved struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(body, &saved); err != nil || saved.SessionID == "" {
		return "", &cli.Error{
			Exit:            cli.ExitFailed,
			Code:            "SESSION_NOT_FOUND",
			Description:     "local session file is unreadable",
			SuggestedAction: "run changegraph analyze",
		}
	}
	return saved.SessionID, nil
}

func runAuthorReview(ctx context.Context, repo, dir, sessionID, base, head string) (authorResult, error) {
	store, err := sqlite.Open(ctx, filepath.Join(dir, sessionsDBName))
	if err != nil {
		return authorResult{}, workerError(err)
	}
	defer store.Close()
	client, model, tokens, err := modelClient(store)
	if err != nil {
		return authorResult{}, workerError(err)
	}
	envSet := os.Getenv(envMaxTokens) != ""
	tokens = walk.AnnotationTokens(tokens, envSet)
	limit, err := envInt64(envLimit, 0)
	if err != nil {
		return authorResult{}, workerError(err)
	}
	gated := packetGate{inner: client, ledger: store, model: model, limit: limit, tokens: tokens}
	return authorReview(ctx, repo, dir, sessionID, base, head, gated, tokens)
}

type packetGate struct {
	inner  analysis.ModelClient
	ledger analysis.BudgetLedger
	model  string
	limit  int64
	tokens int
}

func (p packetGate) Analyze(ctx context.Context, req analysis.Request) (analysis.Response, error) {
	chars := 1
	if len(req.Messages) > 0 {
		chars = len(req.Messages[0].Content)
	}
	src := walk.CeilingSource{Model: p.model, LimitMicros: p.limit, OutputTokens: p.tokens, InputChars: chars, Now: time.Now()}
	gate, ok := analysis.NewModelGate(p.inner, p.ledger, src, analysis.DefaultOutgoingPolicy()).(*analysis.ModelGate)
	if !ok || gate == nil {
		return analysis.Response{}, errors.New("model gate is required")
	}
	gate.LimitMicros = p.limit
	req.Model = p.model
	req.MaxTokens = p.tokens
	return gate.Analyze(ctx, req)
}

func workerError(err error) error {
	if err == nil {
		return nil
	}
	if _, ok := err.(*cli.Error); ok {
		return err
	}
	return &cli.Error{
		Exit:            cli.ExitFailed,
		Code:            "WORKER",
		Description:     err.Error(),
		SuggestedAction: "retry after the local worker starts",
	}
}
