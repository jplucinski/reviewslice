package cli

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/presentation"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
	"github.com/jedrz/changegraph/internal/transport/localapi"
	"github.com/spf13/cobra"
)

const (
	// ExitOK is a completed command.
	ExitOK = 0
	// ExitFailed is an operation that did not complete. Stderr carries a code and a next action.
	ExitFailed = 1
	// ExitUsage is a missing or unknown invocation.
	ExitUsage = 2
	// ExitUnavailable is a command whose handler is owned by a later task.
	ExitUnavailable = 3
	// ExitArtifact means an export snapshot does not match the stored session.
	ExitArtifact = 4

	sessionFileName = "cli-session.json"
	envLoseFirst    = "CHANGEGRAPH_LOSE_FIRST_RESPONSE"
)

// Error is a CLI failure with a stable exit code, a public code, and a next action.
type Error struct {
	Exit            int
	Code            string
	Description     string
	SuggestedAction string
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	msg := e.Code + ": " + e.Description
	if e.SuggestedAction != "" {
		msg += "; next: " + e.SuggestedAction
	}
	return msg
}

// Dependencies is supplied by the composition root.
// Connect returns the human-credential local API client for one state directory.
// Serve runs the worker bootstrap until the process is signaled.
// Commands write JSON to Stdout and do not read stdin.
type Dependencies struct {
	Stdout  io.Writer
	Connect func(ctx context.Context, stateDir string) (*localapi.Client, error)
	Serve   func(ctx context.Context, stateDir string) error
}

type savedSession struct {
	SessionID string             `json:"sessionId"`
	JobID     string             `json:"jobId"`
	Version   int64              `json:"version"`
	Snapshot  review.SnapshotRef `json:"snapshot"`
	Repo      string             `json:"repo"`
}

type commandData struct {
	CommandID string `json:"commandId"`
	SessionID string `json:"sessionId"`
	Version   int64  `json:"version"`
	JobID     string `json:"jobId"`
}

type feedbackData struct {
	TargetID string `json:"targetId"`
	Verdict  string `json:"verdict"`
	Comment  string `json:"comment,omitempty"`
}

type sessionData struct {
	SessionID string             `json:"sessionId"`
	Version   int64              `json:"version"`
	State     string             `json:"state"`
	Snapshot  review.SnapshotRef `json:"snapshot"`
	Feedback  []feedbackData     `json:"feedback"`
}

type jobData struct {
	JobID string `json:"jobId"`
	State string `json:"state"`
}

type viewData struct {
	Entries []struct {
		ID string `json:"id"`
	} `json:"entries"`
}

type coverageData struct {
	StrictCoverageLabel string `json:"strictCoverageLabel"`
	Denominator         int    `json:"denominator"`
	ReadinessOK         bool   `json:"readinessOk"`
	VisitedDistinct     int    `json:"visitedDistinct"`
}

// NewRoot builds the changegraph command tree.
// Session commands call localapi.Client. serve delegates to Dependencies.Serve.
// mcp and doctor are stubs until their handlers exist.
func NewRoot(deps Dependencies) *cobra.Command {
	root := &cobra.Command{
		Use:           "changegraph",
		Short:         "Local change review",
		SilenceErrors: true,
		SilenceUsage:  true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return usage("expected a subcommand")
		},
	}
	root.CompletionOptions.DisableDefaultCmd = true
	root.PersistentFlags().String("repo", "", "repository path")
	root.PersistentFlags().String("state-dir", "", "worker state directory")

	root.AddCommand(
		commandInit(deps),
		commandAnalyze(deps),
		commandStatus(deps),
		commandResume(deps),
		commandExport(deps),
		commandValidate(deps),
		commandFeedback(deps),
		commandServe(deps),
		NewAuditCommand(deps),
		NewDigestCommand(deps),
		commandStub("mcp", "mcp handler is not registered"),
		commandStub("doctor", "doctor handler is not registered"),
	)
	return root
}

func commandInit(deps Dependencies) *cobra.Command {
	return &cobra.Command{
		Use:   "init",
		Short: "Check a repository and prepare its state directory",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmdContext(cmd)
			repo, err := repoPath(cmd)
			if err != nil {
				return err
			}
			if err := requireRepo(ctx, repo); err != nil {
				return err
			}
			dir, err := statePath(cmd, repo)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return failed("STATE", err.Error(), "choose a writable --state-dir")
			}
			return writeJSON(writer(cmd, deps), map[string]string{"repo": repo, "stateDir": dir})
		},
	}
}

func commandAnalyze(deps Dependencies) *cobra.Command {
	return &cobra.Command{
		Use:   "analyze",
		Short: "Bind a session to the repository snapshot and request analysis",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmdContext(cmd)
			repo, err := repoPath(cmd)
			if err != nil {
				return err
			}
			if err := requireRepo(ctx, repo); err != nil {
				return err
			}
			snap, err := snapshotFromGit(ctx, repo)
			if err != nil {
				return err
			}
			dir, err := statePath(cmd, repo)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return failed("STATE", err.Error(), "choose a writable --state-dir")
			}
			client, err := connect(ctx, deps, dir)
			if err != nil {
				return err
			}
			rt := &runtime{client: client}
			created, err := rt.command(ctx, localapi.Request{
				Op:   localapi.OpCommand,
				Kind: string(localapi.CommandCreateSession),
				Payload: localapi.CreateSessionPayload{
					Snapshot: snap,
				},
			})
			if err != nil {
				return err
			}
			var opened commandData
			if err := decodeData(created, &opened); err != nil {
				return err
			}
			version := opened.Version
			analyzed, err := rt.command(ctx, localapi.Request{
				Op:              localapi.OpCommand,
				Kind:            string(localapi.CommandRequestAnalysis),
				SessionID:       opened.SessionID,
				ExpectedVersion: &version,
				Payload: localapi.RequestAnalysisPayload{
					AnalysisID: "analysis-" + snap.HeadSHA,
				},
			})
			if err != nil {
				return err
			}
			var job commandData
			if err := decodeData(analyzed, &job); err != nil {
				return err
			}
			saved := savedSession{
				SessionID: opened.SessionID,
				JobID:     job.JobID,
				Version:   opened.Version,
				Snapshot:  snap,
				Repo:      repo,
			}
			if err := writeSession(dir, saved); err != nil {
				return err
			}
			return writeJSON(writer(cmd, deps), map[string]any{
				"sessionId": saved.SessionID,
				"jobId":     saved.JobID,
				"version":   saved.Version,
				"snapshot":  saved.Snapshot,
			})
		},
	}
}

func commandStatus(deps Dependencies) *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show the stored session, snapshot, job, and feedback",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmdContext(cmd)
			dir, err := statePath(cmd, "")
			if err != nil {
				return err
			}
			saved, err := readSession(dir)
			if err != nil {
				return err
			}
			client, err := connect(ctx, deps, dir)
			if err != nil {
				return err
			}
			rt := &runtime{client: client}
			session, err := rt.loadSession(ctx, saved.SessionID)
			if err != nil {
				return err
			}
			job, err := rt.loadJob(ctx, saved.SessionID, saved.JobID)
			if err != nil {
				return err
			}
			if session.Feedback == nil {
				session.Feedback = []feedbackData{}
			}
			return writeJSON(writer(cmd, deps), map[string]any{
				"sessionId": session.SessionID,
				"version":   session.Version,
				"state":     session.State,
				"jobId":     job.JobID,
				"jobState":  job.State,
				"snapshot":  session.Snapshot,
				"feedback":  session.Feedback,
			})
		},
	}
}

func commandFeedback(deps Dependencies) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "feedback",
		Short: "Record human feedback on a claim",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmdContext(cmd)
			target, _ := cmd.Flags().GetString("target")
			verdict, _ := cmd.Flags().GetString("verdict")
			comment, _ := cmd.Flags().GetString("comment")
			switch verdict {
			case string(engine.FeedbackCorrect), string(engine.FeedbackIncorrect), string(engine.FeedbackMissing):
			default:
				return usage("verdict must be correct, incorrect, or missing")
			}
			dir, err := statePath(cmd, "")
			if err != nil {
				return err
			}
			saved, err := readSession(dir)
			if err != nil {
				return err
			}
			client, err := connect(ctx, deps, dir)
			if err != nil {
				return err
			}
			rt := &runtime{client: client}
			session, err := rt.loadSession(ctx, saved.SessionID)
			if err != nil {
				return err
			}
			version := session.Version
			resp, err := rt.command(ctx, localapi.Request{
				Op:              localapi.OpCommand,
				Kind:            string(localapi.CommandRecordFeedback),
				SessionID:       saved.SessionID,
				ExpectedVersion: &version,
				Payload: localapi.FeedbackPayload{
					TargetID: review.NodeID(target),
					Verdict:  engine.FeedbackVerdict(verdict),
					Comment:  comment,
					Snapshot: session.Snapshot,
				},
			})
			if err != nil {
				return err
			}
			var recorded commandData
			if err := decodeData(resp, &recorded); err != nil {
				return err
			}
			saved.Version = recorded.Version
			if err := writeSession(dir, saved); err != nil {
				return err
			}
			return writeJSON(writer(cmd, deps), map[string]any{
				"sessionId": saved.SessionID,
				"version":   recorded.Version,
				"targetId":  target,
				"verdict":   verdict,
			})
		},
	}
	cmd.Flags().String("target", "", "feedback target id")
	cmd.Flags().String("verdict", "", "correct, incorrect, or missing")
	cmd.Flags().String("comment", "", "feedback comment")
	_ = cmd.MarkFlagRequired("target")
	_ = cmd.MarkFlagRequired("verdict")
	return cmd
}

func commandExport(deps Dependencies) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "export",
		Short: "Write a deterministic report for the stored session",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmdContext(cmd)
			format, _ := cmd.Flags().GetString("format")
			output, _ := cmd.Flags().GetString("output")
			reportFormat, err := reportFormat(format)
			if err != nil {
				return err
			}
			dir, err := statePath(cmd, "")
			if err != nil {
				return err
			}
			saved, err := readSession(dir)
			if err != nil {
				return err
			}
			client, err := connect(ctx, deps, dir)
			if err != nil {
				return err
			}
			rt := &runtime{client: client}
			session, err := rt.loadSession(ctx, saved.SessionID)
			if err != nil {
				return err
			}
			coverage, err := rt.loadCoverage(ctx, saved.SessionID, session.Snapshot)
			if err != nil {
				return err
			}
			nodes, err := rt.loadNodes(ctx, saved.SessionID)
			if err != nil {
				return err
			}
			graph := review.Graph{
				SchemaVersion: source.SchemaVersion,
				GraphID:       review.GraphID("graph-" + saved.SessionID),
				Snapshot:      session.Snapshot,
				Nodes:         nodes,
				Edges:         []review.Edge{},
				Assessments:   []review.Assessment{},
			}
			var buf strings.Builder
			if err := presentation.RenderReport(&buf, graph, coverage, presentation.ReportOptions{
				Format:         reportFormat,
				OmitTimestamps: true,
			}); err != nil {
				return failed("EXPORT", err.Error(), "export json, markdown, or cgl for this session")
			}
			if err := os.WriteFile(output, []byte(buf.String()), 0o644); err != nil {
				return failed("EXPORT", err.Error(), "choose a writable --output path")
			}
			return writeJSON(writer(cmd, deps), map[string]any{"path": output, "bytes": buf.Len()})
		},
	}
	cmd.Flags().String("format", "json", "json, markdown, or cgl")
	cmd.Flags().String("output", "", "export file path")
	_ = cmd.MarkFlagRequired("output")
	return cmd
}

func commandValidate(deps Dependencies) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "validate",
		Short: "Check that a JSON export matches the stored session snapshot",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmdContext(cmd)
			file, _ := cmd.Flags().GetString("file")
			body, err := os.ReadFile(file)
			if err != nil {
				return failed("EXPORT", err.Error(), "pass the JSON export with --file")
			}
			var doc struct {
				Snapshot review.SnapshotRef `json:"snapshot"`
			}
			if err := json.Unmarshal(body, &doc); err != nil {
				return failed("EXPORT", "export is not JSON", "pass a json export")
			}
			dir, err := statePath(cmd, "")
			if err != nil {
				return err
			}
			saved, err := readSession(dir)
			if err != nil {
				return err
			}
			client, err := connect(ctx, deps, dir)
			if err != nil {
				return err
			}
			rt := &runtime{client: client}
			session, err := rt.loadSession(ctx, saved.SessionID)
			if err != nil {
				return err
			}
			if doc.Snapshot != session.Snapshot {
				return &Error{
					Exit:            ExitArtifact,
					Code:            "ARTIFACT_SHA",
					Description:     "export snapshot does not match the session",
					SuggestedAction: "export again for this session",
				}
			}
			return writeJSON(writer(cmd, deps), map[string]any{"ok": true})
		},
	}
	cmd.Flags().String("file", "", "JSON export to check")
	_ = cmd.MarkFlagRequired("file")
	return cmd
}

func commandResume(deps Dependencies) *cobra.Command {
	return &cobra.Command{
		Use:   "resume",
		Short: "Resume the stored analysis job from a validated checkpoint",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmdContext(cmd)
			dir, err := statePath(cmd, "")
			if err != nil {
				return err
			}
			saved, err := readSession(dir)
			if err != nil {
				return err
			}
			if saved.JobID == "" {
				return failed("JOB_NOT_FOUND", "session has no job", "run changegraph analyze")
			}
			client, err := connect(ctx, deps, dir)
			if err != nil {
				return err
			}
			rt := &runtime{client: client}
			session, err := rt.loadSession(ctx, saved.SessionID)
			if err != nil {
				return err
			}
			version := session.Version
			_, err = rt.command(ctx, localapi.Request{
				Op:              localapi.OpCommand,
				Kind:            string(localapi.CommandResumeJob),
				SessionID:       saved.SessionID,
				ExpectedVersion: &version,
				Payload:         localapi.JobPayload{JobID: saved.JobID},
			})
			return err
		},
	}
}

func commandServe(deps Dependencies) *cobra.Command {
	return &cobra.Command{
		Use:   "serve",
		Short: "Run the local worker until interrupted",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if deps.Serve == nil {
				return failed("WORKER", "worker bootstrap is not configured", "run the changegraph binary")
			}
			dir, err := statePath(cmd, "")
			if err != nil {
				return err
			}
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return failed("STATE", err.Error(), "choose a writable --state-dir")
			}
			if err := deps.Serve(cmdContext(cmd), dir); err != nil {
				return asCLI(err)
			}
			return nil
		},
	}
}

func commandStub(use, description string) *cobra.Command {
	return &cobra.Command{
		Use:   use,
		Short: description,
		RunE: func(*cobra.Command, []string) error {
			return &Error{
				Exit:            ExitUnavailable,
				Code:            "NOT_AVAILABLE",
				Description:     description,
				SuggestedAction: "use the local commands",
			}
		},
	}
}

type runtime struct {
	client *localapi.Client
}

func (rt *runtime) command(ctx context.Context, req localapi.Request) (localapi.Response, error) {
	req, err := prepare(req, true)
	if err != nil {
		return localapi.Response{}, err
	}
	resp, err := rt.client.Call(ctx, req)
	lost := err == nil && os.Getenv(envLoseFirst) == "1"
	if lost {
		err = errors.New("lost response")
	}
	if err != nil && ctx.Err() == nil {
		resp, err = rt.client.Call(ctx, req)
	}
	if err != nil {
		return resp, failed("TRANSPORT", err.Error(), "retry the same command")
	}
	if resp.Error != nil {
		action := resp.Error.SuggestedAction
		if action == "" {
			action = "retry the command"
		}
		return resp, &Error{Exit: ExitFailed, Code: resp.Error.Code, Description: resp.Error.Code, SuggestedAction: action}
	}
	if resp.StatusCode != 0 && resp.StatusCode != http.StatusOK {
		return resp, failed("HTTP", fmt.Sprintf("status %d", resp.StatusCode), "retry the command")
	}
	return resp, nil
}

func (rt *runtime) query(ctx context.Context, req localapi.Request) (localapi.Response, error) {
	req, err := prepare(req, false)
	if err != nil {
		return localapi.Response{}, err
	}
	resp, err := rt.client.Call(ctx, req)
	if err != nil {
		return resp, failed("TRANSPORT", err.Error(), "retry the query")
	}
	if resp.Error != nil {
		action := resp.Error.SuggestedAction
		if action == "" {
			action = "retry the query"
		}
		return resp, &Error{Exit: ExitFailed, Code: resp.Error.Code, Description: resp.Error.Code, SuggestedAction: action}
	}
	return resp, nil
}

func (rt *runtime) loadSession(ctx context.Context, id string) (sessionData, error) {
	resp, err := rt.query(ctx, localapi.Request{
		Op:        localapi.OpQuery,
		Kind:      string(localapi.QueryGetSession),
		SessionID: id,
		Payload:   struct{}{},
	})
	if err != nil {
		return sessionData{}, err
	}
	var session sessionData
	if err := decodeData(resp, &session); err != nil {
		return sessionData{}, err
	}
	return session, nil
}

func (rt *runtime) loadJob(ctx context.Context, sessionID, jobID string) (jobData, error) {
	resp, err := rt.query(ctx, localapi.Request{
		Op:        localapi.OpQuery,
		Kind:      string(localapi.QueryGetJob),
		SessionID: sessionID,
		Payload:   localapi.JobPayload{JobID: jobID},
	})
	if err != nil {
		return jobData{}, err
	}
	var job jobData
	if err := decodeData(resp, &job); err != nil {
		return jobData{}, err
	}
	return job, nil
}

func (rt *runtime) loadCoverage(ctx context.Context, sessionID string, snap review.SnapshotRef) (engine.CoverageReport, error) {
	resp, err := rt.query(ctx, localapi.Request{
		Op:        localapi.OpQuery,
		Kind:      string(localapi.QueryGetCoverage),
		SessionID: sessionID,
		Payload:   struct{}{},
	})
	if err != nil {
		return engine.CoverageReport{}, err
	}
	var wire coverageData
	if err := decodeData(resp, &wire); err != nil {
		return engine.CoverageReport{}, err
	}
	return engine.CoverageReport{
		Snapshot:            snap,
		StrictCoverageLabel: wire.StrictCoverageLabel,
		Denominator:         wire.Denominator,
		ReadinessOK:         wire.ReadinessOK,
		VisitedDistinct:     wire.VisitedDistinct,
	}, nil
}

func (rt *runtime) loadNodes(ctx context.Context, sessionID string) ([]review.Node, error) {
	resp, err := rt.query(ctx, localapi.Request{
		Op:        localapi.OpQuery,
		Kind:      string(localapi.QueryGetView),
		SessionID: sessionID,
		Payload:   localapi.GetViewPayload{Lens: "behavior"},
	})
	if err != nil {
		return nil, err
	}
	var view viewData
	if err := decodeData(resp, &view); err != nil {
		return nil, err
	}
	nodes := make([]review.Node, 0, len(view.Entries))
	for _, entry := range view.Entries {
		if entry.ID == "" {
			continue
		}
		nodeResp, err := rt.query(ctx, localapi.Request{
			Op:        localapi.OpQuery,
			Kind:      string(localapi.QueryGetNode),
			SessionID: sessionID,
			Payload:   localapi.GetNodePayload{NodeID: review.NodeID(entry.ID)},
		})
		if err != nil {
			return nil, err
		}
		var node review.Node
		if err := decodeData(nodeResp, &node); err != nil {
			return nil, err
		}
		nodes = append(nodes, node)
	}
	return nodes, nil
}

func prepare(req localapi.Request, command bool) (localapi.Request, error) {
	if req.Protocol == 0 {
		req.Protocol = localapi.ProtocolMajor
	}
	if req.SchemaVersion == "" {
		req.SchemaVersion = localapi.SchemaVersion
	}
	if req.CorrelationID == "" {
		id, err := newID("corr-")
		if err != nil {
			return localapi.Request{}, err
		}
		req.CorrelationID = id
	}
	if command && req.CommandID == "" {
		id, err := newID("cmd-")
		if err != nil {
			return localapi.Request{}, err
		}
		req.CommandID = id
	}
	return req, nil
}

func connect(ctx context.Context, deps Dependencies, dir string) (*localapi.Client, error) {
	if deps.Connect == nil {
		return nil, failed("WORKER", "local API client is not configured", "run the changegraph binary")
	}
	client, err := deps.Connect(ctx, dir)
	if err != nil {
		return nil, asCLI(err)
	}
	if client == nil {
		return nil, failed("WORKER", "local API client is missing", "retry the command")
	}
	return client, nil
}

func snapshotFromGit(ctx context.Context, repo string) (review.SnapshotRef, error) {
	head, err := gitOutput(ctx, repo, "rev-parse", "HEAD")
	if err != nil {
		return review.SnapshotRef{}, failed("GIT", err.Error(), "commit in the repository before analyze")
	}
	base, err := gitOutput(ctx, repo, "rev-parse", "--verify", "HEAD~1")
	if err != nil {
		base = head
	}
	dirty := ""
	porcelain, err := gitOutput(ctx, repo, "status", "--porcelain")
	if err != nil {
		return review.SnapshotRef{}, failed("GIT", err.Error(), "check git status")
	}
	if porcelain != "" {
		sum := sha256.Sum256([]byte(porcelain))
		dirty = hex.EncodeToString(sum[:])
	}
	return review.SnapshotRef{
		RepoID:           review.RepoID(repo),
		BaseSHA:          base,
		HeadSHA:          head,
		DirtyContentHash: dirty,
	}, nil
}

func requireRepo(ctx context.Context, repo string) error {
	out, err := gitOutput(ctx, repo, "rev-parse", "--is-inside-work-tree")
	if err != nil || out != "true" {
		return &Error{
			Exit:            ExitFailed,
			Code:            "NOT_A_REPOSITORY",
			Description:     "path is not a git work tree",
			SuggestedAction: "pass a git repository with --repo",
		}
	}
	return nil
}

func gitOutput(ctx context.Context, repo string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", repo}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func repoPath(cmd *cobra.Command) (string, error) {
	repo, _ := cmd.Flags().GetString("repo")
	if repo == "" {
		repo = "."
	}
	return absPath(repo)
}

func statePath(cmd *cobra.Command, repo string) (string, error) {
	dir, _ := cmd.Flags().GetString("state-dir")
	if dir != "" {
		return absPath(dir)
	}
	if repo == "" {
		var err error
		repo, err = repoPath(cmd)
		if err != nil {
			return "", err
		}
	}
	return filepath.Join(repo, ".changegraph"), nil
}

func absPath(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", failed("PATH", err.Error(), "pass a usable path")
	}
	return filepath.Clean(abs), nil
}

func readSession(dir string) (savedSession, error) {
	body, err := os.ReadFile(filepath.Join(dir, sessionFileName))
	if err != nil {
		if os.IsNotExist(err) {
			return savedSession{}, &Error{
				Exit:            ExitFailed,
				Code:            "SESSION_NOT_FOUND",
				Description:     "no local session",
				SuggestedAction: "run changegraph analyze",
			}
		}
		return savedSession{}, failed("SESSION_NOT_FOUND", err.Error(), "run changegraph analyze")
	}
	var saved savedSession
	if err := json.Unmarshal(body, &saved); err != nil || saved.SessionID == "" {
		return savedSession{}, &Error{
			Exit:            ExitFailed,
			Code:            "SESSION_NOT_FOUND",
			Description:     "local session file is unreadable",
			SuggestedAction: "run changegraph analyze",
		}
	}
	return saved, nil
}

func writeSession(dir string, saved savedSession) error {
	body, err := json.Marshal(saved)
	if err != nil {
		return failed("STATE", err.Error(), "retry the command")
	}
	if err := os.WriteFile(filepath.Join(dir, sessionFileName), body, 0o600); err != nil {
		return failed("STATE", err.Error(), "choose a writable --state-dir")
	}
	return nil
}

func reportFormat(name string) (presentation.ReportFormat, error) {
	switch presentation.ReportFormat(name) {
	case presentation.FormatJSON:
		return presentation.FormatJSON, nil
	case presentation.FormatMarkdown, "md":
		return presentation.FormatMarkdown, nil
	case presentation.FormatCGL:
		return presentation.FormatCGL, nil
	default:
		return "", usage("format must be json, markdown, or cgl")
	}
}

func decodeData(resp localapi.Response, dst any) error {
	if len(resp.Data) == 0 {
		return failed("INVALID", "response has no data", "retry the command")
	}
	if err := json.Unmarshal(resp.Data, dst); err != nil {
		return failed("INVALID", err.Error(), "retry the command")
	}
	return nil
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return failed("OUTPUT", err.Error(), "retry the command")
	}
	return nil
}

func writer(cmd *cobra.Command, deps Dependencies) io.Writer {
	if deps.Stdout != nil {
		return deps.Stdout
	}
	return cmd.OutOrStdout()
}

func cmdContext(cmd *cobra.Command) context.Context {
	if cmd != nil && cmd.Context() != nil {
		return cmd.Context()
	}
	return context.Background()
}

func newID(prefix string) (string, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", failed("ID", err.Error(), "retry the command")
	}
	return prefix + hex.EncodeToString(buf[:]), nil
}

func usage(description string) error {
	return &Error{Exit: ExitUsage, Code: "USAGE", Description: description, SuggestedAction: "run changegraph --help"}
}

func failed(code, description, action string) error {
	return &Error{Exit: ExitFailed, Code: code, Description: description, SuggestedAction: action}
}

func asCLI(err error) error {
	var ee *Error
	if errors.As(err, &ee) {
		return ee
	}
	return failed("WORKER", err.Error(), "retry the command")
}
