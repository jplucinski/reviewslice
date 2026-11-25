package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jedrz/changegraph/internal/adapters/mcp"
	"github.com/jedrz/changegraph/internal/adapters/openrouter"
	"github.com/jedrz/changegraph/internal/adapters/sqlite"
	"github.com/jedrz/changegraph/internal/agent"
	"github.com/jedrz/changegraph/internal/analysis"
	"github.com/jedrz/changegraph/internal/cli"
	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/presentation"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/transport/localapi"
	"github.com/jedrz/changegraph/internal/worker"
	"github.com/spf13/cobra"
)

const (
	sessionsDBName = "sessions.db"

	envAPIKey    = "CHANGEGRAPH_OPENROUTER_API_KEY"
	envModel     = "CHANGEGRAPH_OPENROUTER_MODEL"
	envEndpoint  = "CHANGEGRAPH_OPENROUTER_ENDPOINT"
	envLimit     = "CHANGEGRAPH_BUDGET_LIMIT_MICROS"
	envTimeout   = "CHANGEGRAPH_MODEL_TIMEOUT"
	envMaxTokens = "CHANGEGRAPH_MODEL_MAX_TOKENS"
)

// application is the worker composition: one sqlite file is the session store,
// the budget ledger, and the checkpoint store.
type application struct {
	store    *sqlite.Store
	sched    *engine.Scheduler
	services localapi.Services
}

func composeApplication(ctx context.Context, dir string) (*application, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	store, err := sqlite.Open(ctx, filepath.Join(dir, sessionsDBName))
	if err != nil {
		return nil, err
	}
	opened := false
	defer func() {
		if !opened {
			_ = store.Close()
		}
	}()

	client, model, maxTokens, err := modelClient(store)
	if err != nil {
		return nil, err
	}
	sched, err := engine.NewScheduler(engine.SchedulerOptions{
		MaxQueue:    8,
		MaxWorkers:  1,
		Runner:      gateRunner{client: client, policy: analysis.DefaultRetryPolicy(), model: model, maxTokens: maxTokens},
		Checkpoints: store,
	})
	if err != nil {
		return nil, err
	}
	svc := engine.NewSessionService(store, sched)
	views := presentation.New(&sessionViews{store: store})
	opened = true
	return &application{
		store:    store,
		sched:    sched,
		services: localapi.NewDispatcher(svc, store, views),
	}, nil
}

func modelClient(ledger analysis.BudgetLedger) (analysis.ModelClient, string, int, error) {
	limit, err := envInt64(envLimit, 0)
	if err != nil {
		return nil, "", 0, err
	}
	if limit < 0 {
		return nil, "", 0, errors.New("budget limit must be zero or positive")
	}
	inner, model, maxTokens, err := providerClient()
	if err != nil {
		return nil, "", 0, err
	}
	gate, ok := analysis.NewModelGate(inner, ledger, unpricedSource{}, analysis.DefaultOutgoingPolicy()).(*analysis.ModelGate)
	if !ok || gate == nil {
		return nil, "", 0, errors.New("model gate is required")
	}
	gate.LimitMicros = limit
	return gate, model, maxTokens, nil
}

func providerClient() (analysis.ModelClient, string, int, error) {
	return providerClientFrom(os.Getenv(envAPIKey), os.Getenv(envModel))
}

// providerClientFrom is the raw OpenRouter client, or offlineModel when the key or model is empty.
// It does not write openrouter.json and it does not wrap a budget gate.
func providerClientFrom(apiKey, model string) (analysis.ModelClient, string, int, error) {
	timeout, err := envDuration(envTimeout, 30*time.Second)
	if err != nil {
		return nil, "", 0, err
	}
	maxTokens, err := envInt(envMaxTokens, 256)
	if err != nil {
		return nil, "", 0, err
	}
	if maxTokens <= 0 {
		return nil, "", 0, errors.New("model max tokens must be positive")
	}
	if apiKey != "" && model != "" {
		httpClient := &http.Client{
			Timeout: timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return errors.New("redirect refused")
			},
			Transport: &http.Transport{Proxy: nil},
		}
		client, err := openrouter.New(openrouter.Config{
			APIKey:   apiKey,
			Model:    model,
			Endpoint: os.Getenv(envEndpoint),
		}, httpClient)
		if err != nil {
			return nil, "", 0, err
		}
		return client, model, maxTokens, nil
	}
	if model == "" {
		model = "unconfigured"
	}
	return offlineModel{}, model, maxTokens, nil
}

// offlineModel refuses analysis when the OpenRouter key or model is unset.
// Previous sessions remain readable without a provider call.
type offlineModel struct{}

func (offlineModel) Analyze(context.Context, analysis.Request) (analysis.Response, error) {
	return analysis.Response{}, fmt.Errorf("openrouter api key and model are not configured: %w", analysis.ErrNotSent)
}

// unpricedSource is the hard cap used until a qualified price profile exists.
// A missing upper price refuses the call before provider HTTP.
type unpricedSource struct{}

func (unpricedSource) Quote(context.Context, analysis.Request) (analysis.PriceQuote, error) {
	return analysis.PriceQuote{}, analysis.ErrPricingUnavailable
}

// gateRunner sends scheduler work through the model gate and its retry policy.
// It does not invent a review graph from the provider text.
type gateRunner struct {
	client    analysis.ModelClient
	policy    analysis.RetryPolicy
	model     string
	maxTokens int
}

func (g gateRunner) Run(ctx context.Context, task engine.AnalysisTask) (analysis.ValidatedFragment, error) {
	if err := ctx.Err(); err != nil {
		return analysis.ValidatedFragment{}, err
	}
	result, err := g.policy.Execute(ctx, g.client, analysis.Request{
		AnalysisID: task.AnalysisID,
		AttemptID:  task.AttemptID,
		Model:      g.model,
		MaxTokens:  g.maxTokens,
		Messages:   []analysis.Message{{Role: "user", Content: "analysis " + task.AnalysisID}},
	}, nil)
	if err != nil {
		return analysis.ValidatedFragment{}, err
	}
	if !result.Complete {
		return analysis.ValidatedFragment{}, errors.New("analysis did not complete")
	}
	return analysis.ValidatedFragment{}, errors.New("analysis fragment is not produced by the worker")
}

// sessionViews adapts the session store to the presentation ports.
// Allowed actions stay empty because the engine does not export an action policy.
type sessionViews struct {
	store *sqlite.Store
}

func (s *sessionViews) LoadAggregate(ctx context.Context, id engine.SessionID) (engine.SessionAggregate, error) {
	if s == nil || s.store == nil {
		return engine.SessionAggregate{}, errors.New("session store is required")
	}
	return s.store.Load(ctx, id)
}

func (s *sessionViews) AllowedActions(ctx context.Context, agg engine.SessionAggregate) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if agg.State == "" {
		return nil, presentation.ErrSessionNotFound
	}
	return []string{}, nil
}

func (s *sessionViews) Read(ctx context.Context, ref review.SourceRef) (presentation.SnapshotBlob, error) {
	if err := ctx.Err(); err != nil {
		return presentation.SnapshotBlob{}, err
	}
	if ref.Path == "" {
		return presentation.SnapshotBlob{}, errors.New("snapshot path is required")
	}
	return presentation.SnapshotBlob{}, errors.New("snapshot blob is not in the session store")
}

func envInt64(key string, fallback int64) (int64, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback, nil
	}
	return strconv.ParseInt(raw, 10, 64)
}

func envInt(key string, fallback int) (int, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback, nil
	}
	return strconv.Atoi(raw)
}

func newRootCommand() *cobra.Command {
	root := cli.NewRoot(cli.Dependencies{
		Stdout:  os.Stdout,
		Connect: connectWorker,
		Serve:   serveFromCLI,
	})
	root.AddCommand(versionCommand(), indexCommand(), tuiCommand(), agentCommand(), demoCommand())
	wireMCP(root)
	wireDoctor(root)
	root.Flags().String("base", "", "base revision; default is the parent of HEAD")
	root.Flags().String("head", "", "head revision; default is HEAD")
	root.RunE = runBareReview
	return root
}

func wireDoctor(root *cobra.Command) {
	for _, cmd := range root.Commands() {
		if cmd.Name() != "doctor" {
			continue
		}
		cmd.Short = "Print a local diagnostic report without sending it"
		cmd.Flags().Bool("bundle", false, "preview the redacted bundle manifest")
		cmd.RunE = runDoctor
		return
	}
}

func runDoctor(cmd *cobra.Command, _ []string) error {
	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	repo, err := cmd.Flags().GetString("repo")
	if err != nil {
		return err
	}
	preview, err := cmd.Flags().GetBool("bundle")
	if err != nil {
		return err
	}
	limit, err := envInt64(envLimit, 0)
	if err != nil {
		return &cli.Error{
			Exit:            cli.ExitFailed,
			Code:            "BUDGET",
			Description:     "budget limit is not a number",
			SuggestedAction: "set CHANGEGRAPH_BUDGET_LIMIT_MICROS to an integer",
		}
	}
	req := cli.DoctorRequest{
		CorrelationID: "local-doctor",
		JobState:      "UNKNOWN",
		Provenance:    "UNKNOWN",
		Budgets: []cli.BudgetLine{{
			ID:          "configured",
			LimitMicros: limit,
			Status:      "UNKNOWN",
		}},
		RepoMissing:   repoMissing(repo),
		PreviewBundle: preview,
	}
	if preview {
		req.Config = diagnosticConfig()
		req.Redactor = configRedactor{}
	}
	report, err := cli.Doctor(ctx, req)
	if err != nil {
		return &cli.Error{
			Exit:            cli.ExitFailed,
			Code:            "DOCTOR",
			Description:     "diagnostic report failed",
			SuggestedAction: "retry doctor",
		}
	}
	enc := json.NewEncoder(cmd.OutOrStdout())
	enc.SetEscapeHTML(false)
	if err := enc.Encode(report); err != nil {
		return &cli.Error{
			Exit:            cli.ExitFailed,
			Code:            "OUTPUT",
			Description:     "diagnostic report could not be written",
			SuggestedAction: "retry doctor",
		}
	}
	if len(report.Findings) == 0 {
		return nil
	}
	finding := report.Findings[0]
	return &cli.Error{
		Exit:            cli.ExitFailed,
		Code:            finding.Code,
		Description:     finding.Description,
		SuggestedAction: finding.NextAction,
	}
}

func diagnosticConfig() string {
	return "model=" + os.Getenv(envModel) + "\napi_key=" + os.Getenv(envAPIKey)
}

func repoMissing(repo string) bool {
	repo = strings.TrimSpace(repo)
	if repo == "" {
		repo = "."
	}
	info, err := os.Stat(repo)
	if err != nil || !info.IsDir() {
		return true
	}
	info, err = os.Stat(filepath.Join(repo, ".git"))
	return err != nil || info == nil
}

type configRedactor struct{}

func (configRedactor) Redact(ctx context.Context, config string) (string, error) {
	policy := analysis.DefaultOutgoingPolicy()
	if key := os.Getenv(envAPIKey); key != "" {
		policy.CanarySecrets = []string{key}
	}
	out, err := analysis.PrepareOutgoingRequest(ctx, analysis.Request{
		Messages: []analysis.Message{{Role: "user", Content: config}},
	}, policy)
	if err != nil || len(out.Messages) == 0 {
		return "", errors.New("configuration could not be redacted")
	}
	return out.Messages[0].Content, nil
}

func wireMCP(root *cobra.Command) {
	for _, cmd := range root.Commands() {
		if cmd.Name() != "mcp" {
			continue
		}
		cmd.Short = "Serve the semantic API over MCP stdio"
		cmd.RunE = runMCP
		return
	}
}

func runMCP(cmd *cobra.Command, _ []string) error {
	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	dir, err := mcpStateDir(cmd)
	if err != nil {
		return &cli.Error{
			Exit:            cli.ExitFailed,
			Code:            "STATE",
			Description:     err.Error(),
			SuggestedAction: "pass a usable --state-dir",
		}
	}
	client, err := connectAgent(ctx, dir)
	if err != nil {
		return &cli.Error{
			Exit:            cli.ExitFailed,
			Code:            "MCP",
			Description:     err.Error(),
			SuggestedAction: "start the worker and retry",
		}
	}
	server := mcp.NewServer(agent.New(agent.NewClient(client)), agent.AgentPrincipal{ID: localapi.AgentActorID}, os.Stderr)
	if err := mcp.RunStdio(ctx, server); err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, io.EOF) {
		return &cli.Error{
			Exit:            cli.ExitFailed,
			Code:            "MCP",
			Description:     err.Error(),
			SuggestedAction: "retry the mcp command",
		}
	}
	return nil
}

func mcpStateDir(cmd *cobra.Command) (string, error) {
	dir, err := cmd.Flags().GetString("state-dir")
	if err != nil {
		return "", err
	}
	if dir == "" {
		repo, err := cmd.Flags().GetString("repo")
		if err != nil {
			return "", err
		}
		if repo == "" {
			repo = "."
		}
		abs, err := filepath.Abs(repo)
		if err != nil {
			return "", err
		}
		return filepath.Join(filepath.Clean(abs), ".changegraph"), nil
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	return filepath.Clean(abs), nil
}

func connectWorker(ctx context.Context, dir string) (*localapi.Client, error) {
	return connectLoopback(ctx, dir, false)
}

func connectAgent(ctx context.Context, dir string) (*localapi.Client, error) {
	return connectLoopback(ctx, dir, true)
}

func connectLoopback(ctx context.Context, dir string, agentChannel bool) (*localapi.Client, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	ep, err := worker.StartOrConnect(ctx, worker.Config{Dir: dir})
	if err != nil {
		return nil, err
	}
	tokenPath := ep.Credentials.Human
	if agentChannel {
		tokenPath = ep.Credentials.Agent
	}
	if tokenPath == "" {
		return nil, errors.New("credential file is required")
	}
	if !filepath.IsAbs(tokenPath) {
		tokenPath = filepath.Join(dir, tokenPath)
	}
	token, err := os.ReadFile(tokenPath)
	if err != nil {
		return nil, err
	}
	httpClient := &http.Client{
		Timeout: 30 * time.Second,
		Transport: &http.Transport{
			Proxy:             nil,
			DisableKeepAlives: true,
		},
	}
	return localapi.NewClient(localapi.Endpoint{
		Port:       ep.Port,
		Protocol:   ep.Protocol,
		InstanceID: ep.InstanceID,
		Token:      strings.TrimSpace(string(token)),
	}, httpClient), nil
}

func serveFromCLI(ctx context.Context, dir string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.Setenv(workerDirEnv, dir); err != nil {
		return err
	}
	code := serveProcess()
	if code != 0 {
		return &cli.Error{
			Exit:            cli.ExitFailed,
			Code:            "WORKER",
			Description:     "worker stopped",
			SuggestedAction: "read the worker log and retry",
		}
	}
	return nil
}

func envDuration(key string, fallback time.Duration) (time.Duration, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback, nil
	}
	return time.ParseDuration(raw)
}

var (
	_ localapi.Commands         = (*engine.Service)(nil)
	_ localapi.SessionReader    = (*sqlite.Store)(nil)
	_ localapi.Views            = (*presentation.Service)(nil)
	_ engine.CheckpointStore    = (*sqlite.Store)(nil)
	_ analysis.BudgetLedger     = (*sqlite.Store)(nil)
	_ engine.AnalysisRunner     = gateRunner{}
	_ presentation.ViewSource   = (*sessionViews)(nil)
	_ presentation.SourceReader = (*sessionViews)(nil)
	_ analysis.PriceSource      = unpricedSource{}
	_ analysis.ModelClient      = offlineModel{}
	_ cli.ConfigRedactor        = configRedactor{}
)
