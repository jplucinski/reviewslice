package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jedrz/changegraph/internal/adapters/openrouter"
	"github.com/jedrz/changegraph/internal/adapters/sqlite"
	"github.com/jedrz/changegraph/internal/analysis"
	"github.com/jedrz/changegraph/internal/cli"
	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
	"github.com/jedrz/changegraph/internal/source/git"
	"github.com/jedrz/changegraph/internal/transport/localapi"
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
	apiKey, modelName, err := reviewCredentials(ctx, dir, true)
	if err != nil {
		return err
	}
	if _, err := runAuthorReview(ctx, repo, dir, sessionID, base, head, apiKey, modelName); err != nil {
		return err
	}
	store, err := sqlite.Open(ctx, filepath.Join(dir, sessionsDBName))
	if err != nil {
		return workerError(err)
	}
	defer store.Close()
	agg, err := store.Load(ctx, engine.SessionID(sessionID))
	if err != nil {
		return workerError(err)
	}
	blobs, err := loadDeck(ctx, repo, agg.Graph)
	if err != nil {
		return workerError(err)
	}
	snap := agg.Snapshot
	if snap.RepoID == "" {
		snap = agg.Graph.Snapshot
	}
	model := tui.NewReview(agg.Graph, blobs).WithDecision(tui.FormInput{
		Ctx:       ctx,
		Commands:  deckCommands{svc: engine.NewSessionService(store, nil), store: store},
		SessionID: agg.ID,
		ActorID:   localapi.HumanActorID,
		Target:    "ch",
		Snapshot:  snap,
		Version:   agg.Version,
	})
	program := tea.NewProgram(model)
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
	apiKey, modelName, err := reviewCredentials(ctx, dir, false)
	if err != nil {
		return err
	}
	result, err := runAuthorReview(ctx, repo, dir, sessionID, base, head, apiKey, modelName)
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

func runAuthorReview(ctx context.Context, repo, dir, sessionID, base, head, apiKey, modelName string) (authorResult, error) {
	store, err := sqlite.Open(ctx, filepath.Join(dir, sessionsDBName))
	if err != nil {
		return authorResult{}, workerError(err)
	}
	defer store.Close()
	client, model, tokens, err := providerClientFrom(apiKey, modelName)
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
	return authorReview(ctx, repo, dir, sessionID, base, head, model, gated, tokens)
}

func reviewCredentials(ctx context.Context, dir string, prompt bool) (string, string, error) {
	file, err := openrouter.Load(dir)
	if err != nil {
		return "", "", openrouterFileError(err)
	}
	key, model, keyFromEnv, _ := openrouter.Resolve(os.Getenv(envAPIKey), os.Getenv(envModel), file)
	if !prompt || (key != "" && model != "") {
		return key, model, nil
	}
	return promptOpenRouter(ctx, dir, key, model, keyFromEnv)
}

func promptOpenRouter(ctx context.Context, dir, key, model string, keyFromEnv bool) (string, string, error) {
	timeout, err := envDuration(envTimeout, 30*time.Second)
	if err != nil {
		return "", "", err
	}
	endpoint := os.Getenv(envEndpoint)
	program := tea.NewProgram(tui.NewSetup(tui.SetupInput{
		Ctx:        ctx,
		Key:        key,
		Model:      model,
		KeyFromEnv: keyFromEnv,
		List: func(ctx context.Context, key string) ([]string, error) {
			httpClient := &http.Client{
				Timeout: timeout,
				CheckRedirect: func(*http.Request, []*http.Request) error {
					return errors.New("redirect refused")
				},
				Transport: &http.Transport{Proxy: nil},
			}
			return openrouter.ListModels(ctx, endpoint, key, httpClient)
		},
		SaveKey:   func(value string) error { return saveOpenRouterField(dir, value, "") },
		SaveModel: func(value string) error { return saveOpenRouterField(dir, "", value) },
	}))
	final, err := program.Run()
	if err != nil {
		return "", "", &cli.Error{
			Exit:            cli.ExitFailed,
			Code:            "TUI",
			Description:     err.Error(),
			SuggestedAction: "run tui in a terminal",
		}
	}
	done, ok := final.(tui.SetupModel)
	if !ok {
		return "", "", &cli.Error{
			Exit:            cli.ExitFailed,
			Code:            "TUI",
			Description:     "setup screen returned the wrong model",
			SuggestedAction: "run tui in a terminal",
		}
	}
	return done.Key(), done.ChosenModel(), nil
}

func openrouterFileError(err error) error {
	return &cli.Error{
		Exit:            cli.ExitFailed,
		Code:            "OPENROUTER",
		Description:     "openrouter.json is unreadable: " + err.Error(),
		SuggestedAction: "fix or remove openrouter.json in the state directory",
	}
}

func saveOpenRouterField(dir, key, model string) error {
	file, err := openrouter.Load(dir)
	if err != nil {
		return openrouterFileError(err)
	}
	if key != "" {
		file.APIKey = key
	}
	if model != "" {
		file.Model = model
	}
	return openrouter.Save(dir, file)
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

func loadDeck(ctx context.Context, repo string, g review.Graph) (map[string]walk.Blob, error) {
	reader, err := git.Open(repo, source.ChangeSet{Snapshot: g.Snapshot})
	if err != nil {
		return nil, err
	}
	return walk.LoadBlobs(ctx, g, reader.Read)
}

type deckCommands struct {
	svc   *engine.Service
	store engine.SessionStore
}

func (c deckCommands) RecordDecision(ctx context.Context, cmd engine.DecisionCommand, actor engine.Actor) (engine.CommandResult, error) {
	return c.svc.RecordDecision(ctx, cmd, actor)
}

func (c deckCommands) RecordFeedback(ctx context.Context, cmd engine.FeedbackCommand, actor engine.Actor) (engine.CommandResult, error) {
	return c.svc.RecordFeedback(ctx, cmd, actor)
}

func (c deckCommands) RequestAnalysis(ctx context.Context, cmd engine.RequestAnalysisCommand) (engine.JobRef, error) {
	return c.svc.RequestAnalysis(ctx, cmd)
}

func (c deckCommands) LoadSession(ctx context.Context, id engine.SessionID) (engine.SessionAggregate, error) {
	return c.store.Load(ctx, id)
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
