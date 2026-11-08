// Package e2e drives the public review lifecycle against one changegraph binary.
package e2e

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/presentation"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/transport/localapi"
	"github.com/jedrz/changegraph/internal/tui"
	"github.com/jedrz/changegraph/internal/worker"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

// ModelBoundary is the loopback HTTP edge substituted for the model provider.
// The lifecycle consumer owns the fake and reports how many calls it observed.
type ModelBoundary interface {
	URL() string
	Calls() int
}

// Fixture is the repository note and the human decision applied to it.
type Fixture struct {
	Note           string
	DecisionNode   string
	DecisionReason string
}

// Input is one lifecycle run on a single binary.
type Input struct {
	Binary     string
	Repo       string
	StateDir   string
	ExportPath string
	Model      ModelBoundary
	Fixture    Fixture
}

// Evidence is the public result of analyze, decision, new SHA, stale, reanalyze, export, and restart.
type Evidence struct {
	BuildSHA256            string
	RestartBuildSHA256     string
	SameBinary             bool
	Binary                 string
	SessionID              string
	RepoID                 string
	AnalyzeBaseSHA         string
	AnalyzeHeadSHA         string
	AnalyzeJobID           string
	AnalyzeJobState        string
	DecisionNodeID         string
	DecisionStatus         string
	DecisionHeadSHA        string
	BranchHeadSHA          string
	SessionHeadBeforeSHA   string
	NextHeadSHA            string
	SessionHeadAfterSHA    string
	HistoricalDecisionHead string
	StaleCode              string
	ReanalyzeJobID         string
	ReanalyzeJobState      string
	ViewHeadSHA            string
	ExportPath             string
	RestartExportPath      string
	FirstInstanceID        string
	RestartInstanceID      string
	RestartSessionID       string
	RestartHeadSHA         string
	RestartDecisions       int
	ReplayDecisions        int
	ModelEndpoint          string
	ModelCalls             int
}

type commandData struct {
	SessionID string `json:"sessionId"`
	Version   int64  `json:"version"`
	JobID     string `json:"jobId"`
}

type decisionData struct {
	NodeID   string             `json:"nodeId"`
	Status   string             `json:"status"`
	Snapshot review.SnapshotRef `json:"snapshot"`
}

type sessionData struct {
	SessionID string             `json:"sessionId"`
	Version   int64              `json:"version"`
	State     string             `json:"state"`
	Snapshot  review.SnapshotRef `json:"snapshot"`
	Decisions []decisionData     `json:"decisions"`
}

// SurfaceReading is one platform's session, coverage, and decision status.
type SurfaceReading struct {
	Surface         string
	SessionID       string
	HeadSHA         string
	BaseSHA         string
	SessionState    string
	JobState        string
	DecisionStatus  string
	CommandStatus   string
	Denominator     int
	ReadinessOK     bool
	VisitedDistinct int
	StrictLabel     string
}

// KeyCase is one keyboard scenario and the focus, conflict, and text it kept.
type KeyCase struct {
	ID         string
	Focus      string
	Conflict   bool
	TextKept   bool
	Status     string
	FocusError string
	TextLoss   string
}

// Matrix is the surface and keyboard result for one binary.
type Matrix struct {
	Surfaces      []SurfaceReading
	Keys          []KeyCase
	DecisionCount int
}

type jobData struct {
	JobID string `json:"jobId"`
	State string `json:"state"`
}

type viewData struct {
	Snapshot review.SnapshotRef `json:"snapshot"`
}

type analyzeDoc struct {
	SessionID string             `json:"sessionId"`
	JobID     string             `json:"jobId"`
	Version   int64              `json:"version"`
	Snapshot  review.SnapshotRef `json:"snapshot"`
}

// RunLifecycle runs analyze, a human decision, a new SHA, stale rejection,
// reanalysis, export, and a worker restart on the binary in in.Binary.
func RunLifecycle(ctx context.Context, in Input) (Evidence, error) {
	var ev Evidence
	if err := ctx.Err(); err != nil {
		return ev, err
	}
	if err := validateInput(in); err != nil {
		return ev, err
	}
	build, err := hashFile(ctx, in.Binary)
	if err != nil {
		return ev, err
	}
	ev.BuildSHA256 = build
	ev.Binary = in.Binary
	ev.ModelEndpoint = in.Model.URL()

	var pid int
	defer func() {
		if pid > 1 {
			_ = releaseWorker(in.StateDir, pid)
		}
	}()

	if err := prepareRepo(ctx, in.Repo, in.Fixture.Note); err != nil {
		return ev, err
	}
	env := commandEnv(in.Model.URL())
	if err := runCLI(ctx, in.Binary, env, "init", "--repo", in.Repo, "--state-dir", in.StateDir); err != nil {
		return ev, err
	}
	stdout, err := runCLIOutput(ctx, in.Binary, env, "analyze", "--repo", in.Repo, "--state-dir", in.StateDir)
	if err != nil {
		return ev, err
	}
	var analyzed analyzeDoc
	if err := json.Unmarshal([]byte(stdout), &analyzed); err != nil {
		return ev, fmt.Errorf("analyze response: %w", err)
	}
	if analyzed.SessionID == "" || analyzed.JobID == "" || analyzed.Snapshot.HeadSHA == "" || analyzed.Snapshot.BaseSHA == "" {
		return ev, fmt.Errorf("analyze did not bind a session")
	}
	ev.SessionID = analyzed.SessionID
	ev.RepoID = string(analyzed.Snapshot.RepoID)
	ev.AnalyzeBaseSHA = analyzed.Snapshot.BaseSHA
	ev.AnalyzeHeadSHA = analyzed.Snapshot.HeadSHA
	ev.AnalyzeJobID = analyzed.JobID

	api, ep, workerPID, err := openWorker(ctx, in.StateDir)
	if err != nil {
		return ev, err
	}
	pid = workerPID
	ev.FirstInstanceID = ep.InstanceID
	state, err := waitJob(ctx, api, analyzed.SessionID, analyzed.JobID)
	if err != nil {
		return ev, err
	}
	ev.AnalyzeJobState = state

	session, err := loadSession(ctx, api, analyzed.SessionID, "t55-session")
	if err != nil {
		return ev, err
	}
	decisionReq := localapi.Request{
		Op:              localapi.OpCommand,
		Kind:            string(localapi.CommandRecordDecision),
		CommandID:       "t55-decision",
		CorrelationID:   "t55-decision",
		SessionID:       analyzed.SessionID,
		ExpectedVersion: &session.Version,
		Payload: localapi.DecisionPayload{
			NodeID:   review.NodeID(in.Fixture.DecisionNode),
			Status:   engine.DecisionHumanReview,
			Reason:   in.Fixture.DecisionReason,
			Snapshot: session.Snapshot,
		},
	}
	decided, err := callData[commandData](ctx, api, decisionReq)
	if err != nil {
		return ev, fmt.Errorf("decision: %w", err)
	}
	session, err = loadSession(ctx, api, analyzed.SessionID, "t55-session-decided")
	if err != nil {
		return ev, err
	}
	if len(session.Decisions) != 1 {
		return ev, fmt.Errorf("decision count %d", len(session.Decisions))
	}
	ev.DecisionNodeID = session.Decisions[0].NodeID
	ev.DecisionStatus = session.Decisions[0].Status
	ev.DecisionHeadSHA = session.Decisions[0].Snapshot.HeadSHA
	if decided.Version != session.Version {
		return ev, fmt.Errorf("decision version %d session %d", decided.Version, session.Version)
	}

	nextHead, err := commitNext(ctx, in.Repo, in.Fixture.Note)
	if err != nil {
		return ev, err
	}
	ev.BranchHeadSHA = nextHead
	session, err = loadSession(ctx, api, analyzed.SessionID, "t55-session-branch")
	if err != nil {
		return ev, err
	}
	ev.SessionHeadBeforeSHA = session.Snapshot.HeadSHA
	if session.Snapshot.HeadSHA != analyzed.Snapshot.HeadSHA {
		return ev, fmt.Errorf("branch moved session head to %s", session.Snapshot.HeadSHA)
	}

	nextSnap := session.Snapshot
	nextSnap.HeadSHA = nextHead
	updated, err := callData[commandData](ctx, api, localapi.Request{
		Op:              localapi.OpCommand,
		Kind:            string(localapi.CommandUpdateSnapshot),
		CommandID:       "t55-snapshot",
		CorrelationID:   "t55-snapshot",
		SessionID:       analyzed.SessionID,
		ExpectedVersion: &session.Version,
		Payload:         localapi.UpdateSnapshotPayload{Snapshot: nextSnap},
	})
	if err != nil {
		return ev, fmt.Errorf("update snapshot: %w", err)
	}
	ev.NextHeadSHA = nextHead
	session, err = loadSession(ctx, api, analyzed.SessionID, "t55-session-next")
	if err != nil {
		return ev, err
	}
	ev.SessionHeadAfterSHA = session.Snapshot.HeadSHA
	if session.Snapshot.HeadSHA != nextHead || updated.Version != session.Version {
		return ev, fmt.Errorf("session head %s version %d", session.Snapshot.HeadSHA, session.Version)
	}
	if len(session.Decisions) == 0 {
		return ev, errors.New("decision history missing after snapshot update")
	}
	ev.HistoricalDecisionHead = session.Decisions[0].Snapshot.HeadSHA

	staleResp, err := call(ctx, api, localapi.Request{
		Op:              localapi.OpCommand,
		Kind:            string(localapi.CommandRecordDecision),
		CommandID:       "t55-stale",
		CorrelationID:   "t55-stale",
		SessionID:       analyzed.SessionID,
		ExpectedVersion: &session.Version,
		Payload: localapi.DecisionPayload{
			NodeID:   review.NodeID(in.Fixture.DecisionNode),
			Status:   engine.DecisionHumanReview,
			Reason:   "old snapshot",
			Snapshot: analyzed.Snapshot,
		},
	})
	if err != nil {
		return ev, fmt.Errorf("stale decision: %w", err)
	}
	if staleResp.Error == nil || staleResp.Error.Code != localapi.CodeStaleSnapshot {
		return ev, fmt.Errorf("stale response %+v", staleResp.Error)
	}
	ev.StaleCode = staleResp.Error.Code
	session, err = loadSession(ctx, api, analyzed.SessionID, "t55-session-stale")
	if err != nil {
		return ev, err
	}
	if len(session.Decisions) != 1 || session.Decisions[0].Snapshot.HeadSHA != analyzed.Snapshot.HeadSHA {
		return ev, fmt.Errorf("stale write changed history %+v", session.Decisions)
	}

	again, err := callData[commandData](ctx, api, localapi.Request{
		Op:              localapi.OpCommand,
		Kind:            string(localapi.CommandRequestAnalysis),
		CommandID:       "t55-reanalyze",
		CorrelationID:   "t55-reanalyze",
		SessionID:       analyzed.SessionID,
		ExpectedVersion: &session.Version,
		Payload:         localapi.RequestAnalysisPayload{AnalysisID: "analysis-" + nextHead},
	})
	if err != nil {
		return ev, fmt.Errorf("reanalyze: %w", err)
	}
	if again.JobID == "" || again.JobID == analyzed.JobID {
		return ev, fmt.Errorf("reanalyze job %q", again.JobID)
	}
	ev.ReanalyzeJobID = again.JobID
	againState, err := waitJob(ctx, api, analyzed.SessionID, again.JobID)
	if err != nil {
		return ev, err
	}
	ev.ReanalyzeJobState = againState

	view, err := callData[viewData](ctx, api, localapi.Request{
		Op:            localapi.OpQuery,
		Kind:          string(localapi.QueryGetView),
		CorrelationID: "t55-view",
		SessionID:     analyzed.SessionID,
		Payload:       localapi.GetViewPayload{Lens: "behavior"},
	})
	if err != nil {
		return ev, fmt.Errorf("view: %w", err)
	}
	ev.ViewHeadSHA = view.Snapshot.HeadSHA

	if err := os.MkdirAll(filepath.Dir(in.ExportPath), 0o755); err != nil {
		return ev, err
	}
	if err := runCLI(ctx, in.Binary, env, "export", "--state-dir", in.StateDir, "--format", "json", "--output", in.ExportPath); err != nil {
		pid = currentPID(in.StateDir)
		return ev, err
	}
	ev.ExportPath = in.ExportPath

	if err := releaseWorker(in.StateDir, pid); err != nil {
		return ev, err
	}
	pid = 0
	restartBuild, err := hashFile(ctx, in.Binary)
	if err != nil {
		return ev, err
	}
	ev.RestartBuildSHA256 = restartBuild
	ev.SameBinary = restartBuild == build
	restartExport := filepath.Join(filepath.Dir(in.ExportPath), "restart.json")
	if err := runCLI(ctx, in.Binary, env, "export", "--state-dir", in.StateDir, "--format", "json", "--output", restartExport); err != nil {
		pid = currentPID(in.StateDir)
		return ev, err
	}
	ev.RestartExportPath = restartExport
	api, ep, workerPID, err = openWorker(ctx, in.StateDir)
	if err != nil {
		return ev, err
	}
	pid = workerPID
	ev.RestartInstanceID = ep.InstanceID
	session, err = loadSession(ctx, api, analyzed.SessionID, "t55-session-restart")
	if err != nil {
		return ev, err
	}
	ev.RestartSessionID = session.SessionID
	ev.RestartHeadSHA = session.Snapshot.HeadSHA
	ev.RestartDecisions = len(session.Decisions)

	replayReq := decisionReq
	replayReq.CorrelationID = "t55-replay"
	replayReq.ExpectedVersion = &session.Version
	if _, err := callData[commandData](ctx, api, replayReq); err != nil {
		return ev, fmt.Errorf("replay: %w", err)
	}
	session, err = loadSession(ctx, api, analyzed.SessionID, "t55-session-replay")
	if err != nil {
		return ev, err
	}
	ev.ReplayDecisions = len(session.Decisions)
	ev.ModelCalls = in.Model.Calls()
	return ev, nil
}

func validateInput(in Input) error {
	if in.Binary == "" || in.Repo == "" || in.StateDir == "" || in.ExportPath == "" {
		return errors.New("binary, repo, state directory, and export path are required")
	}
	if in.Model == nil || in.Model.URL() == "" {
		return errors.New("model boundary is required")
	}
	if strings.TrimSpace(in.Fixture.Note) == "" || in.Fixture.DecisionNode == "" {
		return errors.New("fixture note and decision node are required")
	}
	return nil
}

func prepareRepo(ctx context.Context, repo, note string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.MkdirAll(repo, 0o755); err != nil {
		return err
	}
	if _, err := git(ctx, "", "init", repo); err != nil {
		return err
	}
	if _, err := git(ctx, repo, "config", "user.email", "fixture@example.com"); err != nil {
		return err
	}
	if _, err := git(ctx, repo, "config", "user.name", "fixture"); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(repo, "notes.txt"), []byte(note), 0o644); err != nil {
		return err
	}
	if _, err := git(ctx, repo, "add", "notes.txt"); err != nil {
		return err
	}
	_, err := git(ctx, repo, "commit", "-m", "analyze")
	return err
}

func commitNext(ctx context.Context, repo, note string) (string, error) {
	if _, err := git(ctx, repo, "checkout", "-b", "other"); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(repo, "notes.txt"), []byte(note+"next\n"), 0o644); err != nil {
		return "", err
	}
	if _, err := git(ctx, repo, "add", "notes.txt"); err != nil {
		return "", err
	}
	if _, err := git(ctx, repo, "commit", "-m", "next sha"); err != nil {
		return "", err
	}
	return git(ctx, repo, "rev-parse", "HEAD")
}

func git(ctx context.Context, repo string, args ...string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	full := append([]string{}, args...)
	if repo != "" {
		full = append([]string{"-C", repo}, args...)
	}
	cmd := exec.CommandContext(ctx, "git", full...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, trimOutput(out))
	}
	return strings.TrimSpace(string(out)), nil
}

func openWorker(ctx context.Context, dir string) (*localapi.Client, worker.Endpoint, int, error) {
	ep, err := worker.Discover(ctx, dir)
	if err != nil {
		return nil, worker.Endpoint{}, 0, err
	}
	pid, err := readPID(ctx, dir)
	if err != nil {
		return nil, worker.Endpoint{}, 0, err
	}
	token, err := readCredential(dir, ep.Credentials.Human)
	if err != nil {
		return nil, worker.Endpoint{}, 0, err
	}
	api := localapi.NewClient(localapi.Endpoint{
		Port:       ep.Port,
		Protocol:   ep.Protocol,
		InstanceID: ep.InstanceID,
		Token:      token,
	}, &http.Client{
		Timeout: 30 * time.Second,
		Transport: &http.Transport{
			Proxy:             nil,
			DisableKeepAlives: true,
		},
	})
	return api, ep, pid, nil
}

func readCredential(dir, name string) (string, error) {
	if name == "" || strings.Contains(name, "..") || strings.ContainsAny(name, `/\`) {
		return "", errors.New("credential ref")
	}
	body, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(body)), nil
}

func currentPID(dir string) int {
	pid, err := readPID(context.Background(), dir)
	if err != nil {
		return 0
	}
	return pid
}

func readPID(ctx context.Context, dir string) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	body, err := os.ReadFile(filepath.Join(dir, "discovery.json"))
	if err != nil {
		return 0, err
	}
	var doc struct {
		PID int `json:"pid"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return 0, err
	}
	if doc.PID <= 1 {
		return 0, fmt.Errorf("worker pid %d", doc.PID)
	}
	return doc.PID, nil
}

func releaseWorker(dir string, pid int) error {
	proc, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	if err := proc.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return err
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		_, discoverErr := worker.Discover(ctx, dir)
		cancel()
		held, lockErr := worker.LockHeld(dir)
		if discoverErr != nil && lockErr == nil && !held {
			return nil
		}
		time.Sleep(30 * time.Millisecond)
	}
	return errors.New("worker did not release the state directory")
}

func loadSession(ctx context.Context, api *localapi.Client, id, corr string) (sessionData, error) {
	return callData[sessionData](ctx, api, localapi.Request{
		Op:            localapi.OpQuery,
		Kind:          string(localapi.QueryGetSession),
		CorrelationID: corr,
		SessionID:     id,
	})
}

func waitJob(ctx context.Context, api *localapi.Client, sessionID, jobID string) (string, error) {
	deadline := time.Now().Add(20 * time.Second)
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		job, err := callData[jobData](ctx, api, localapi.Request{
			Op:            localapi.OpQuery,
			Kind:          string(localapi.QueryGetJob),
			CorrelationID: "t55-job-" + jobID,
			SessionID:     sessionID,
			Payload:       localapi.JobPayload{JobID: jobID},
		})
		if err != nil {
			return "", err
		}
		switch job.State {
		case string(engine.JobQueued), string(engine.JobRunning), string(engine.JobValidating), string(engine.JobRetryWait):
		default:
			if job.State == "" {
				return "", errors.New("job has no state")
			}
			return job.State, nil
		}
		if time.Now().After(deadline) {
			return job.State, fmt.Errorf("job %s stayed %s", jobID, job.State)
		}
		timer := time.NewTimer(20 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return "", ctx.Err()
		case <-timer.C:
		}
	}
}

func callData[T any](ctx context.Context, api *localapi.Client, req localapi.Request) (T, error) {
	var zero T
	resp, err := call(ctx, api, req)
	if err != nil {
		return zero, err
	}
	if resp.Error != nil {
		return zero, fmt.Errorf("%s: %s", resp.Error.Code, resp.Error.SuggestedAction)
	}
	if resp.StatusCode != http.StatusOK {
		return zero, fmt.Errorf("status %d", resp.StatusCode)
	}
	var out T
	if err := json.Unmarshal(resp.Data, &out); err != nil {
		return zero, err
	}
	return out, nil
}

func call(ctx context.Context, api *localapi.Client, req localapi.Request) (localapi.Response, error) {
	if req.Protocol == 0 {
		req.Protocol = localapi.ProtocolMajor
	}
	if req.SchemaVersion == "" {
		req.SchemaVersion = localapi.SchemaVersion
	}
	if req.CorrelationID == "" {
		req.CorrelationID = req.CommandID
	}
	return api.Call(ctx, req)
}

func hashFile(ctx context.Context, path string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	sum := sha256.New()
	if _, err := io.Copy(sum, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}

func runCLI(ctx context.Context, bin string, env []string, args ...string) error {
	_, err := runCLIOutput(ctx, bin, env, args...)
	return err
}

func runCLIOutput(ctx context.Context, bin string, env []string, args ...string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = env
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		return "", fmt.Errorf("%s: %w\n%s", strings.Join(args, " "), err, trimOutput([]byte(stderr.String())))
	}
	return stdout.String(), nil
}

func commandEnv(modelURL string) []string {
	drop := map[string]bool{
		"CHANGEGRAPH_WORKER_MODE":         true,
		"CHANGEGRAPH_STATE_DIR":           true,
		"CHANGEGRAPH_OPENROUTER_API_KEY":  true,
		"CHANGEGRAPH_OPENROUTER_MODEL":    true,
		"CHANGEGRAPH_LOSE_FIRST_RESPONSE": true,
		"CHANGEGRAPH_OPENROUTER_ENDPOINT": true,
		"CHANGEGRAPH_BUDGET_LIMIT_MICROS": true,
		"CHANGEGRAPH_MODEL_TIMEOUT":       true,
		"CHANGEGRAPH_MODEL_MAX_TOKENS":    true,
	}
	var env []string
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if drop[key] {
			continue
		}
		env = append(env, entry)
	}
	return append(env,
		"CHANGEGRAPH_OPENROUTER_API_KEY=fixture-key",
		"CHANGEGRAPH_OPENROUTER_MODEL=fixture-model",
		"CHANGEGRAPH_OPENROUTER_ENDPOINT="+modelURL,
		"CHANGEGRAPH_BUDGET_LIMIT_MICROS=1000000",
		"CHANGEGRAPH_MODEL_TIMEOUT=2s",
		"GIT_TERMINAL_PROMPT=0",
	)
}

func trimOutput(b []byte) string {
	text := strings.TrimSpace(string(b))
	text = strings.ReplaceAll(text, "fixture-key", "[redacted]")
	if len(text) > 2000 {
		return text[:2000]
	}
	return text
}

// RunSurfaceMatrix runs one CLI, TUI, and MCP scenario on the binary and the KB01–KB11 walk.
func RunSurfaceMatrix(ctx context.Context, in Input) (Matrix, error) {
	var mx Matrix
	if err := ctx.Err(); err != nil {
		return mx, err
	}
	if err := validateInput(in); err != nil {
		return mx, err
	}
	var pid int
	defer func() {
		if pid > 1 {
			_ = releaseWorker(in.StateDir, pid)
		}
	}()
	if err := prepareRepo(ctx, in.Repo, in.Fixture.Note); err != nil {
		return mx, err
	}
	env := commandEnv(in.Model.URL())
	if err := runCLI(ctx, in.Binary, env, "init", "--repo", in.Repo, "--state-dir", in.StateDir); err != nil {
		return mx, err
	}
	stdout, err := runCLIOutput(ctx, in.Binary, env, "analyze", "--repo", in.Repo, "--state-dir", in.StateDir)
	if err != nil {
		return mx, err
	}
	var analyzed analyzeDoc
	if err := json.Unmarshal([]byte(stdout), &analyzed); err != nil {
		return mx, fmt.Errorf("analyze response: %w", err)
	}
	if analyzed.SessionID == "" || analyzed.JobID == "" {
		return mx, errors.New("analyze did not bind a session")
	}
	api, _, workerPID, err := openWorker(ctx, in.StateDir)
	if err != nil {
		return mx, err
	}
	pid = workerPID
	if _, err := waitJob(ctx, api, analyzed.SessionID, analyzed.JobID); err != nil {
		return mx, err
	}
	reviews := &engineReviews{api: api}
	keys, err := keyboardMatrix(ctx, api, reviews, analyzed.SessionID, in.Fixture.DecisionNode)
	if err != nil {
		return mx, err
	}
	mx.Keys = keys
	session, err := loadSession(ctx, api, analyzed.SessionID, "t55-surface-final")
	if err != nil {
		return mx, err
	}
	if len(session.Decisions) != 1 {
		return mx, fmt.Errorf("decision count %d", len(session.Decisions))
	}
	decision := session.Decisions[0].Status

	cli, err := readCLI(ctx, in.Binary, env, in.StateDir, in.ExportPath)
	if err != nil {
		return mx, err
	}
	cli.DecisionStatus = decision
	view, err := tui.NewViewClient(api).GetView(ctx, presentation.ViewQuery{
		SessionID: engine.SessionID(analyzed.SessionID),
		Lens:      "behavior",
	})
	if err != nil {
		return mx, fmt.Errorf("tui view: %w", err)
	}
	engineCov, err := readEngineCoverage(ctx, api, analyzed.SessionID)
	if err != nil {
		return mx, err
	}
	engineCov.Surface = "tui"
	engineCov.SessionState = session.State
	engineCov.DecisionStatus = decision
	engineCov.CommandStatus = "view"
	if view.Snapshot.HeadSHA == "" || view.Snapshot.HeadSHA != engineCov.HeadSHA || string(view.SessionID) != analyzed.SessionID {
		return mx, fmt.Errorf("tui view head %s session %s", view.Snapshot.HeadSHA, view.SessionID)
	}
	mcpReading, refusal, err := readMCP(ctx, in.Binary, env, in.StateDir, analyzed.SessionID, in.Fixture.DecisionNode)
	if err != nil {
		return mx, err
	}
	mcpReading.DecisionStatus = decision
	mcpReading.CommandStatus = refusal
	if _, err := loadSession(ctx, api, analyzed.SessionID, "t55-surface-mcp"); err != nil {
		return mx, err
	}
	again, err := loadSession(ctx, api, analyzed.SessionID, "t55-surface-after-mcp")
	if err != nil {
		return mx, err
	}
	if len(again.Decisions) != 1 || again.Decisions[0].Status != decision {
		return mx, fmt.Errorf("mcp changed decisions %+v", again.Decisions)
	}
	mx.DecisionCount = len(again.Decisions)
	mx.Surfaces = []SurfaceReading{cli, engineCov, mcpReading}
	if err := matchSurfaces(mx.Surfaces); err != nil {
		return mx, err
	}
	return mx, nil
}

func matchSurfaces(rows []SurfaceReading) error {
	if len(rows) != 3 {
		return fmt.Errorf("surface count %d", len(rows))
	}
	base := rows[0]
	for _, row := range rows[1:] {
		if row.SessionID != base.SessionID || row.Denominator != base.Denominator || row.ReadinessOK != base.ReadinessOK || row.VisitedDistinct != base.VisitedDistinct || row.StrictLabel != base.StrictLabel || row.DecisionStatus != base.DecisionStatus {
			return fmt.Errorf("%s and %s differ", base.Surface, row.Surface)
		}
		if row.HeadSHA != "" && base.HeadSHA != "" && (row.HeadSHA != base.HeadSHA || row.BaseSHA != base.BaseSHA) {
			return fmt.Errorf("%s head %s %s head %s", base.Surface, base.HeadSHA, row.Surface, row.HeadSHA)
		}
		if row.SessionState != "" && base.SessionState != "" && row.SessionState != base.SessionState {
			return fmt.Errorf("%s state %s %s state %s", base.Surface, base.SessionState, row.Surface, row.SessionState)
		}
	}
	return nil
}

func readCLI(ctx context.Context, bin string, env []string, stateDir, exportPath string) (SurfaceReading, error) {
	var out SurfaceReading
	out.Surface = "cli"
	if err := ctx.Err(); err != nil {
		return out, err
	}
	statusRaw, err := runCLIOutput(ctx, bin, env, "status", "--state-dir", stateDir)
	if err != nil {
		return out, err
	}
	var status struct {
		SessionID string             `json:"sessionId"`
		State     string             `json:"state"`
		JobState  string             `json:"jobState"`
		Snapshot  review.SnapshotRef `json:"snapshot"`
	}
	if err := json.Unmarshal([]byte(statusRaw), &status); err != nil {
		return out, fmt.Errorf("status: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(exportPath), 0o755); err != nil {
		return out, err
	}
	if err := runCLI(ctx, bin, env, "export", "--state-dir", stateDir, "--format", "json", "--output", exportPath); err != nil {
		return out, err
	}
	body, err := os.ReadFile(exportPath)
	if err != nil {
		return out, err
	}
	var exported struct {
		Snapshot struct {
			BaseSHA string `json:"baseSha"`
			HeadSHA string `json:"headSha"`
		} `json:"snapshot"`
		Coverage struct {
			Denominator         int    `json:"denominator"`
			ReadinessOK         bool   `json:"readinessOk"`
			VisitedDistinct     int    `json:"visitedDistinct"`
			StrictCoverageLabel string `json:"strictCoverageLabel"`
		} `json:"coverage"`
	}
	if err := json.Unmarshal(body, &exported); err != nil {
		return out, fmt.Errorf("export: %w", err)
	}
	if exported.Snapshot.HeadSHA == "" || exported.Snapshot.HeadSHA != status.Snapshot.HeadSHA {
		return out, fmt.Errorf("cli head status %s export %s", status.Snapshot.HeadSHA, exported.Snapshot.HeadSHA)
	}
	out.SessionID = status.SessionID
	out.SessionState = status.State
	out.JobState = status.JobState
	out.HeadSHA = status.Snapshot.HeadSHA
	out.BaseSHA = status.Snapshot.BaseSHA
	out.Denominator = exported.Coverage.Denominator
	out.ReadinessOK = exported.Coverage.ReadinessOK
	out.VisitedDistinct = exported.Coverage.VisitedDistinct
	out.StrictLabel = exported.Coverage.StrictCoverageLabel
	out.CommandStatus = status.JobState
	return out, nil
}

func readEngineCoverage(ctx context.Context, api *localapi.Client, sessionID string) (SurfaceReading, error) {
	var out SurfaceReading
	resp, err := call(ctx, api, localapi.Request{
		Op:            localapi.OpQuery,
		Kind:          string(localapi.QueryGetCoverage),
		CorrelationID: "t55-coverage",
		SessionID:     sessionID,
	})
	if err != nil {
		return out, err
	}
	if resp.Error != nil {
		return out, fmt.Errorf("%s: %s", resp.Error.Code, resp.Error.SuggestedAction)
	}
	var wire struct {
		StrictCoverageLabel string `json:"strictCoverageLabel"`
		Denominator         int    `json:"denominator"`
		ReadinessOK         bool   `json:"readinessOk"`
		VisitedDistinct     int    `json:"visitedDistinct"`
	}
	if err := json.Unmarshal(resp.Data, &wire); err != nil {
		return out, fmt.Errorf("coverage: %w", err)
	}
	if resp.Snapshot == nil || resp.Snapshot.HeadSHA == "" {
		return out, errors.New("coverage has no snapshot")
	}
	out.SessionID = sessionID
	out.HeadSHA = resp.Snapshot.HeadSHA
	out.BaseSHA = resp.Snapshot.BaseSHA
	out.Denominator = wire.Denominator
	out.ReadinessOK = wire.ReadinessOK
	out.VisitedDistinct = wire.VisitedDistinct
	out.StrictLabel = wire.StrictCoverageLabel
	return out, nil
}

func readMCP(ctx context.Context, bin string, env []string, stateDir, sessionID, node string) (SurfaceReading, string, error) {
	var out SurfaceReading
	out.Surface = "mcp"
	callCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(callCtx, bin, "mcp", "--state-dir", stateDir)
	cmd.Env = env
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return out, "", err
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return out, "", err
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return out, "", err
	}
	defer func() {
		_ = stdin.Close()
		_ = cmd.Process.Kill()
	}()
	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "t55-surface", Version: "0"}, nil)
	session, err := client.Connect(callCtx, &sdkmcp.IOTransport{Reader: stdout, Writer: stdin}, nil)
	if err != nil {
		return out, "", fmt.Errorf("mcp connect: %w: %s", err, trimOutput([]byte(stderr.String())))
	}
	defer session.Close()
	coverage, err := mcpText(callCtx, session, "get_coverage", map[string]any{
		"sessionId": sessionID, "schemaVersion": localapi.SchemaVersion, "correlationId": "t55-mcp-coverage",
	})
	if err != nil {
		return out, "", err
	}
	parsed, err := parseCoverageText(coverage)
	if err != nil {
		return out, "", err
	}
	parsed.Surface = "mcp"
	overview, err := mcpText(callCtx, session, "get_overview", map[string]any{
		"sessionId": sessionID, "schemaVersion": localapi.SchemaVersion, "lens": "behavior", "correlationId": "t55-mcp-overview",
	})
	if err != nil {
		return out, "", err
	}
	if !strings.Contains(overview, "session:"+sessionID) {
		return out, "", fmt.Errorf("mcp overview missing session: %s", overview)
	}
	res, callErr := session.CallTool(callCtx, &sdkmcp.CallToolParams{
		Name: "record_decision",
		Arguments: map[string]any{
			"sessionId": sessionID, "schemaVersion": localapi.SchemaVersion,
			"nodeId": node, "status": engine.DecisionHumanReview, "correlationId": "t55-mcp-decision",
		},
	})
	refusal := ""
	if callErr != nil {
		refusal = callErr.Error()
	} else if res != nil && res.IsError && len(res.Content) > 0 {
		if text, ok := res.Content[0].(*sdkmcp.TextContent); ok {
			refusal = text.Text
		}
	}
	if !strings.Contains(refusal, "HUMAN_ACTOR_REQUIRED") {
		return out, "", fmt.Errorf("mcp refusal: %s", refusal)
	}
	return parsed, "HUMAN_ACTOR_REQUIRED", nil
}

func mcpText(ctx context.Context, session *sdkmcp.ClientSession, name string, args map[string]any) (string, error) {
	res, err := session.CallTool(ctx, &sdkmcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		return "", fmt.Errorf("%s: %w", name, err)
	}
	if res == nil || res.IsError || len(res.Content) == 0 {
		return "", fmt.Errorf("%s failed", name)
	}
	text, ok := res.Content[0].(*sdkmcp.TextContent)
	if !ok || strings.TrimSpace(text.Text) == "" {
		return "", fmt.Errorf("%s returned no text", name)
	}
	return text.Text, nil
}

func parseCoverageText(text string) (SurfaceReading, error) {
	var out SurfaceReading
	vals := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		if strings.Contains(line, " session:") {
			_, session, ok := strings.Cut(line, " session:")
			if !ok || session == "" {
				return out, fmt.Errorf("coverage session line %q", line)
			}
			out.SessionID = session
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if ok {
			vals[key] = value
		}
	}
	den, err := strconv.Atoi(vals["denominator"])
	if err != nil {
		return out, fmt.Errorf("coverage denominator: %w", err)
	}
	visited, err := strconv.Atoi(vals["visited"])
	if err != nil {
		return out, fmt.Errorf("coverage visited: %w", err)
	}
	ready, err := strconv.ParseBool(vals["readiness"])
	if err != nil {
		return out, fmt.Errorf("coverage readiness: %w", err)
	}
	if out.SessionID == "" {
		return out, errors.New("coverage text has no session")
	}
	out.Denominator = den
	out.VisitedDistinct = visited
	out.ReadinessOK = ready
	out.StrictLabel = vals["strict"]
	return out, nil
}

func keyboardMatrix(ctx context.Context, api *localapi.Client, reviews *engineReviews, sessionID, node string) ([]KeyCase, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	before, err := loadSession(ctx, api, sessionID, "t55-keys")
	if err != nil {
		return nil, err
	}
	decisions := len(before.Decisions)
	kb01, err := keyRegistry()
	if err != nil {
		return nil, err
	}
	kb02, err := keyPalette()
	if err != nil {
		return nil, err
	}
	kb03, err := keyList()
	if err != nil {
		return nil, err
	}
	kb04, err := keyCode(ctx, api, sessionID, decisions)
	if err != nil {
		return nil, err
	}
	kb05, err := keyRationale()
	if err != nil {
		return nil, err
	}
	kb06, err := keySave(ctx, reviews, before, node)
	if err != nil {
		return nil, err
	}
	kb07, err := keyDirty()
	if err != nil {
		return nil, err
	}
	kb08, err := keySearch(ctx, api, sessionID)
	if err != nil {
		return nil, err
	}
	kb09, err := keyFallback()
	if err != nil {
		return nil, err
	}
	kb10, err := keyQuit()
	if err != nil {
		return nil, err
	}
	kb11, err := keyModal(ctx, before, node)
	if err != nil {
		return nil, err
	}
	return []KeyCase{kb01, kb02, kb03, kb04, kb05, kb06, kb07, kb08, kb09, kb10, kb11}, nil
}

func keyRegistry() (KeyCase, error) {
	item := KeyCase{ID: "KB01", Status: "registry"}
	specs := tui.Registry()
	if err := tui.ValidateBindings(specs); err != nil {
		return item, err
	}
	for _, spec := range specs {
		if spec.Action == "" || spec.Help == "" || spec.Scope == "" || len(spec.Binding.Keys()) == 0 {
			return item, fmt.Errorf("binding %s missing action, help, or scope", spec.Action)
		}
	}
	dup := append([]tui.BindingSpec{}, specs...)
	dup = append(dup, specs[0])
	if err := tui.ValidateBindings(dup); err == nil {
		return item, errors.New("duplicate binding was accepted")
	}
	left := tea.KeyPressMsg{Code: tea.KeyLeft}
	list, okList := tui.ResolveAction(left, tui.ScopeList, tui.ActionAvailability{})
	view, okView := tui.ResolveAction(left, tui.ScopeViewport, tui.ActionAvailability{})
	if !okList || !okView || list != tui.ActionNavigationParent || view != tui.ActionViewportLeft {
		item.FocusError = "left arrow shares one context"
		return item, errors.New(item.FocusError)
	}
	item.Focus = string(list) + "/" + string(view)
	return item, nil
}

func keyPalette() (KeyCase, error) {
	item := KeyCase{ID: "KB02", Status: "palette"}
	anchor := tui.ViewAnchor{FocusID: "list"}
	disabled := tui.ActionAvailability{Disabled: map[tui.ActionID]string{tui.ActionSearchOpen: "brak indeksu"}}
	help := tui.HelpText(tui.ScopeList, disabled, true)
	if !strings.Contains(help, "Szukaj") || !strings.Contains(help, "brak indeksu") {
		return item, fmt.Errorf("help map %q", help)
	}
	fromColon := tui.OpenCommandPalette(anchor, tui.ActionAvailability{})
	fromBar, ok := tui.OpenPaletteFromBar(anchor, 0, tui.ActionAvailability{})
	if !ok || !fromColon.Open() || !fromBar.Open() || len(fromColon.Results()) == 0 || len(fromColon.Results()) != len(fromBar.Results()) {
		item.FocusError = "palette from colon and the bar differ"
		return item, errors.New(item.FocusError)
	}
	item.Focus = fromColon.Results()[0].ID
	return item, nil
}

func keyList() (KeyCase, error) {
	item := KeyCase{ID: "KB03", Status: "list"}
	nav := tui.NewNavigator(presentation.NavigationState{
		Lens: "behavior", Graph: surfaceGraph(), GraphPath: []review.NodeID{"a"}, Focus: "a",
	}, nil, "t55-nav")
	var err error
	nav, err = pressNav(nav, tea.KeyPressMsg{Code: tea.KeyDown})
	if err != nil {
		return item, err
	}
	if nav.Selection() != 1 || len(nav.State().History) != 0 {
		return item, fmt.Errorf("down selection %d history %d", nav.Selection(), len(nav.State().History))
	}
	nav, err = pressNav(nav, tea.KeyPressMsg{Code: tea.KeyHome})
	if err != nil {
		return item, err
	}
	if nav.Selection() != 0 {
		return item, fmt.Errorf("home selection %d", nav.Selection())
	}
	nav, err = pressNav(nav, tea.KeyPressMsg{Code: tea.KeyEnter})
	if err != nil {
		return item, err
	}
	if nav.State().Focus != "b" {
		item.FocusError = "enter did not open the next level"
		return item, errors.New(item.FocusError)
	}
	nav, err = pressNav(nav, tea.KeyPressMsg{Code: tea.KeyLeft})
	if err != nil {
		return item, err
	}
	if nav.State().Focus != "a" {
		return item, fmt.Errorf("left focus %s", nav.State().Focus)
	}
	nav, err = pressNav(nav, tea.KeyPressMsg{Code: tea.KeyLeft})
	if err != nil {
		return item, err
	}
	if nav.Notice() != "Poziom główny" || len(nav.State().History) != 0 {
		return item, fmt.Errorf("root notice %s history %d", nav.Notice(), len(nav.State().History))
	}
	nav, err = pressNav(nav, tea.KeyPressMsg{Code: tea.KeyEnter})
	if err != nil {
		return item, err
	}
	nav, err = pressNav(nav, tea.KeyPressMsg{Code: tea.KeyEnter})
	if err != nil {
		return item, err
	}
	nav, err = pressNav(nav, tea.KeyPressMsg{Code: tea.KeyEnter})
	if err != nil {
		return item, err
	}
	if nav.State().Cycle == nil || pathIDs(nav.State().GraphPath) != "a/b/c" {
		return item, fmt.Errorf("cycle path %s", pathIDs(nav.State().GraphPath))
	}
	before := len(nav.State().History)
	nav, err = pressNav(nav, tea.KeyPressMsg{Code: tea.KeyTab})
	if err != nil {
		return item, err
	}
	if nav.Panel() == "" || len(nav.State().History) != before {
		return item, fmt.Errorf("tab panel %s history %d", nav.Panel(), len(nav.State().History))
	}
	item.Focus = string(nav.State().Focus)
	return item, nil
}

func keyCode(ctx context.Context, api *localapi.Client, sessionID string, decisions int) (KeyCase, error) {
	item := KeyCase{ID: "KB04", Status: "code"}
	screen := tui.New(engine.SessionID(sessionID), tui.NewViewClient(api)).WithInputScope(tui.ScopeViewport)
	nav := tui.NewNavigator(presentation.NavigationState{Lens: "behavior", Focus: "a"}, nil, engine.SessionID(sessionID))
	sess := tui.Open(screen, nav, tui.Profile{}).WithScope(tui.ScopeViewport)
	var err error
	sess, _, err = stepSession(sess, tea.KeyPressMsg{Code: tea.KeyRight})
	if err != nil {
		return item, err
	}
	if sess.Place().ViewX != 1 {
		return item, fmt.Errorf("right scroll %d", sess.Place().ViewX)
	}
	sess, _, err = stepSession(sess, tea.KeyPressMsg{Code: tea.KeyLeft})
	if err != nil {
		return item, err
	}
	if sess.Place().ViewX != 0 {
		return item, fmt.Errorf("left scroll %d", sess.Place().ViewX)
	}
	sess, _, err = stepSession(sess, tea.KeyPressMsg{Code: tea.KeyPgDown})
	if err != nil {
		return item, err
	}
	if sess.Place().ViewY == 0 {
		return item, errors.New("page down did not move")
	}
	sess, _, err = stepSession(sess, tea.KeyPressMsg{Code: tea.KeyHome})
	if err != nil {
		return item, err
	}
	if sess.Place().ViewY != 0 {
		return item, fmt.Errorf("home %d", sess.Place().ViewY)
	}
	sess, _, err = stepSession(sess, tea.KeyPressMsg{Code: 'v', Text: "v"})
	if err != nil {
		return item, err
	}
	if sess.Place().Evidence == "" {
		return item, errors.New("evidence mode did not change")
	}
	sess, _, err = stepSession(sess, tea.KeyPressMsg{Code: tea.KeyEscape})
	if err != nil {
		return item, err
	}
	after, err := loadSession(ctx, api, sessionID, "t55-code")
	if err != nil {
		return item, err
	}
	if len(after.Decisions) != decisions {
		return item, fmt.Errorf("code keys changed decisions to %d", len(after.Decisions))
	}
	item.Focus = sess.Place().Focus
	if item.Focus == "" {
		item.FocusError = "code view lost focus"
		return item, errors.New(item.FocusError)
	}
	return item, nil
}

func keyRationale() (KeyCase, error) {
	item := KeyCase{ID: "KB05", Status: "rationale"}
	form, err := openReview(context.Background(), &engineReviews{}, sessionData{
		SessionID: "t55-rationale", Version: 1, Snapshot: review.SnapshotRef{RepoID: "repo", BaseSHA: "base", HeadSHA: "head"},
	}, "claim")
	if err != nil {
		return item, err
	}
	form, err = focusForm(form, "rationale")
	if err != nil {
		return item, err
	}
	typed := "q:rwa/bx?[]"
	form, err = typeForm(form, typed)
	if err != nil {
		return item, err
	}
	var cmd tea.Cmd
	form, cmd = form.Update(tea.PasteMsg{Content: "line-a\nline-b"})
	if cmd != nil {
		return item, errors.New("paste issued a command")
	}
	form, cmd = form.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd != nil {
		return item, errors.New("enter in rationale issued a command")
	}
	text := form.Text("rationale")
	if !strings.Contains(text, typed) || !strings.Contains(text, "line-a\nline-b") || !strings.HasSuffix(text, "\n") {
		item.TextLoss = text
		return item, fmt.Errorf("rationale text %q", text)
	}
	if form.Submitted() || form.FocusID() != "rationale" {
		item.FocusError = form.FocusID()
		return item, fmt.Errorf("rationale focus %s submitted %t", form.FocusID(), form.Submitted())
	}
	item.Focus = form.FocusID()
	item.TextKept = true
	return item, nil
}

func keySave(ctx context.Context, reviews *engineReviews, session sessionData, node string) (KeyCase, error) {
	item := KeyCase{ID: "KB06", Status: "save"}
	empty, err := openReview(ctx, reviews, session, node)
	if err != nil {
		return item, err
	}
	empty, err = focusForm(empty, "save")
	if err != nil {
		return item, err
	}
	empty, cmd := empty.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd != nil || empty.Submitted() || empty.Error() == "" || reviews.accepted != 0 {
		return item, fmt.Errorf("empty rationale submitted error %q accepted %d", empty.Error(), reviews.accepted)
	}
	form, err := openReview(ctx, reviews, session, node)
	if err != nil {
		return item, err
	}
	form, err = focusForm(form, "rationale")
	if err != nil {
		return item, err
	}
	reason := "recorded from the keyboard"
	form, err = typeForm(form, reason)
	if err != nil {
		return item, err
	}
	form, err = focusForm(form, "save")
	if err != nil {
		return item, err
	}
	form, cmd = form.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		return item, errors.New("save did not send a command")
	}
	form, err = applyForm(form, cmd)
	if err != nil {
		return item, err
	}
	if !form.Submitted() || reviews.accepted != 1 || form.Text("rationale") != reason {
		item.TextLoss = form.Text("rationale")
		return item, fmt.Errorf("save submitted %t accepted %d text %q err %s", form.Submitted(), reviews.accepted, form.Text("rationale"), form.Error())
	}
	form, cmd = form.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd != nil || reviews.accepted != 1 {
		return item, fmt.Errorf("repeat save accepted %d", reviews.accepted)
	}
	stale := session
	stale.Snapshot.HeadSHA = "stale-head"
	conflict, err := openReview(ctx, reviews, stale, node)
	if err != nil {
		return item, err
	}
	conflict, err = focusForm(conflict, "rationale")
	if err != nil {
		return item, err
	}
	kept := "kept through conflict"
	conflict, err = typeForm(conflict, kept)
	if err != nil {
		return item, err
	}
	conflict, err = focusForm(conflict, "save")
	if err != nil {
		return item, err
	}
	conflict, cmd = conflict.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		return item, errors.New("conflict save sent no command")
	}
	conflict, err = applyForm(conflict, cmd)
	if err != nil {
		return item, err
	}
	if !conflict.Conflict() || conflict.Submitted() || conflict.Text("rationale") != kept || reviews.accepted != 1 {
		item.TextLoss = conflict.Text("rationale")
		return item, fmt.Errorf("conflict %t text %q accepted %d err %s", conflict.Conflict(), conflict.Text("rationale"), reviews.accepted, conflict.Error())
	}
	item.Conflict = true
	item.TextKept = true
	item.Focus = conflict.FocusID()
	return item, nil
}

func keyDirty() (KeyCase, error) {
	item := KeyCase{ID: "KB07", Status: "dirty"}
	form, err := openReview(context.Background(), &engineReviews{}, sessionData{
		SessionID: "t55-dirty", Version: 1, Snapshot: review.SnapshotRef{RepoID: "repo", BaseSHA: "base", HeadSHA: "head"},
	}, "claim")
	if err != nil {
		return item, err
	}
	form, err = focusForm(form, "rationale")
	if err != nil {
		return item, err
	}
	form, err = typeForm(form, "zachowaj")
	if err != nil {
		return item, err
	}
	var cmd tea.Cmd
	form, cmd = form.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if cmd != nil || !strings.Contains(form.ConfirmQuestion(), "Odrzucić") {
		return item, fmt.Errorf("discard question %q", form.ConfirmQuestion())
	}
	form, cmd = form.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if cmd != nil || form.ConfirmQuestion() != "" || form.Text("rationale") != "zachowaj" || form.FocusID() != "rationale" {
		item.TextLoss = form.Text("rationale")
		item.FocusError = form.FocusID()
		return item, fmt.Errorf("esc returned focus %s text %q", form.FocusID(), form.Text("rationale"))
	}
	form, cmd = form.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if cmd != nil || form.Text("rationale") != "zachowaj" || form.ConfirmQuestion() == "" {
		item.TextLoss = form.Text("rationale")
		return item, fmt.Errorf("ctrl+c text %q question %q", form.Text("rationale"), form.ConfirmQuestion())
	}
	item.Focus = form.FocusID()
	item.TextKept = true
	return item, nil
}

func keySearch(ctx context.Context, api *localapi.Client, sessionID string) (KeyCase, error) {
	item := KeyCase{ID: "KB08", Status: "search"}
	cov, err := readEngineCoverage(ctx, api, sessionID)
	if err != nil {
		return item, err
	}
	anchor := tui.ViewAnchor{FocusID: "kept", Scroll: 2, Path: []string{"a"}}
	query := tui.OpenSearch(anchor, []tui.QueryHit{{ID: "alpha", Title: "alpha"}, {ID: "alpine", Title: "alpine"}})
	query, err = typeQuery(query, "alp")
	if err != nil {
		return item, err
	}
	if query.Selected() != 0 {
		return item, fmt.Errorf("search selected %d", query.Selected())
	}
	query, cmd := query.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	if cmd != nil || query.Selected() != 1 {
		return item, fmt.Errorf("down selected %d", query.Selected())
	}
	empty := tui.OpenSearch(anchor, nil)
	empty, cmd = empty.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd != nil || empty.History() != 0 {
		return item, errors.New("empty search enter changed history")
	}
	if _, opened := empty.Opened(); opened || empty.Notice() != "Brak wyników" {
		return item, fmt.Errorf("empty search notice %q", empty.Notice())
	}
	report := engine.CoverageReport{Denominator: cov.Denominator, ReadinessOK: cov.ReadinessOK, VisitedDistinct: cov.VisitedDistinct, StrictCoverageLabel: cov.StrictLabel}
	decisions := []string{"claim"}
	panel := tui.OpenFilters(anchor, report, decisions, []tui.FilterRow{{ID: "row", Title: "Row"}})
	for i := 0; i < 4 && panel.FocusLabel() != "Zastosuj"; i++ {
		panel, cmd = panel.Update(tea.KeyPressMsg{Code: tea.KeyTab})
		if cmd != nil {
			return item, errors.New("filter tab issued a command")
		}
	}
	if panel.FocusLabel() != "Zastosuj" {
		return item, fmt.Errorf("filter focus %s", panel.FocusLabel())
	}
	panel, cmd = panel.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd != nil || panel.Open() || panel.Coverage().Denominator != cov.Denominator || len(panel.Decisions()) != 1 {
		return item, fmt.Errorf("apply denominator %d decisions %d", panel.Coverage().Denominator, len(panel.Decisions()))
	}
	cancel := tui.OpenFilters(anchor, report, decisions, []tui.FilterRow{{ID: "row", Title: "Row"}})
	cancel, cmd = cancel.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if cmd != nil || cancel.Coverage().Denominator != cov.Denominator || len(cancel.Decisions()) != 1 {
		return item, fmt.Errorf("cancel denominator %d", cancel.Coverage().Denominator)
	}
	after, err := readEngineCoverage(ctx, api, sessionID)
	if err != nil {
		return item, err
	}
	if after.Denominator != cov.Denominator || after.VisitedDistinct != cov.VisitedDistinct || after.ReadinessOK != cov.ReadinessOK || after.StrictLabel != cov.StrictLabel {
		return item, fmt.Errorf("search changed coverage %+v", after)
	}
	item.Focus = query.Place().FocusID
	return item, nil
}

func keyFallback() (KeyCase, error) {
	item := KeyCase{ID: "KB09", Status: "fallback"}
	stroke, _, ok := tui.HistoryFallback(tui.ScopeList)
	if !ok || stroke != "[" || strings.Contains(stroke, "alt") {
		return item, fmt.Errorf("history fallback %q", stroke)
	}
	nav := tui.NewNavigator(presentation.NavigationState{
		Lens: "behavior", Graph: surfaceGraph(), GraphPath: []review.NodeID{"a"}, Focus: "a",
	}, nil, "t55-fallback")
	var err error
	nav, err = pressNav(nav, tea.KeyPressMsg{Code: tea.KeyTab})
	if err != nil {
		return item, err
	}
	if nav.Panel() != "column" || len(nav.State().History) != 0 {
		item.FocusError = nav.Panel()
		return item, fmt.Errorf("tab panel %s history %d", nav.Panel(), len(nav.State().History))
	}
	nav, err = pressNav(nav, tea.KeyPressMsg{Code: tea.KeyEnter})
	if err != nil {
		return item, err
	}
	if nav.State().Focus != "b" {
		return item, fmt.Errorf("enter focus %s", nav.State().Focus)
	}
	nav, err = pressNav(nav, tea.KeyPressMsg{Code: '[', Text: "["})
	if err != nil {
		return item, err
	}
	if nav.State().Focus != "a" {
		return item, fmt.Errorf("fallback back focus %s", nav.State().Focus)
	}
	selected := nav.Selection()
	nav, cmd := nav.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if cmd != nil || nav.State().Focus != "a" || nav.Selection() != selected {
		item.FocusError = string(nav.State().Focus)
		return item, fmt.Errorf("resize focus %s selection %d", nav.State().Focus, nav.Selection())
	}
	screen := tui.New(engine.SessionID("t55-fallback"), idleView{}).WithInputScope(tui.ScopeList)
	sess := tui.Open(screen, nav, tui.Profile{Mouse: false}).WithScope(tui.ScopeList)
	if sess.View().MouseMode != tea.MouseModeNone {
		return item, errors.New("mouse mode is on")
	}
	focus := sess.Place().Focus
	sess, _, err = stepSession(sess, tea.WindowSizeMsg{Width: 100, Height: 30})
	if err != nil {
		return item, err
	}
	if sess.Place().Focus != focus || focus == "" {
		item.FocusError = sess.Place().Focus
		return item, fmt.Errorf("resize focus %s", sess.Place().Focus)
	}
	item.Focus = sess.Place().Focus
	return item, nil
}

func keyQuit() (KeyCase, error) {
	item := KeyCase{ID: "KB10", Status: "quit"}
	worker := &runningWorker{running: true}
	screen := tui.New(engine.SessionID("t55-quit"), idleView{})
	nav := tui.NewNavigator(presentation.NavigationState{Focus: "a"}, nil, "t55-quit")
	sess := tui.Open(screen, nav, tui.Profile{}).WithWorker(worker)
	next, cmd, err := stepSession(sess, tea.KeyPressMsg{Code: 'q', Text: "q"})
	if err != nil {
		return item, err
	}
	if cmd == nil || !next.Restored() || !worker.running {
		return item, fmt.Errorf("quit restored %t worker %t", next.Restored(), worker.running)
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		return item, errors.New("quit did not restore the terminal")
	}
	counter := &cancelCount{}
	list := tui.OpenJobCancel([]engine.Job{{ID: "done", State: engine.JobSucceeded}}, "", counter)
	var listCmd tea.Cmd
	list, listCmd = list.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	if listCmd != nil || counter.n != 0 || !list.Listing() || list.Confirming() {
		return item, fmt.Errorf("x without an active job confirming %t cancelled %d", list.Confirming(), counter.n)
	}
	live := tui.OpenJobCancel([]engine.Job{{ID: "job-live", State: engine.JobRunning}}, "job-live", counter)
	if !live.Confirming() || live.ConfirmLabel() != "Nie" {
		return item, errors.New("selected job did not ask for confirmation")
	}
	live, listCmd = live.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	if listCmd != nil {
		return item, errors.New("confirm move issued a command")
	}
	live, listCmd = live.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if listCmd == nil {
		return item, errors.New("confirmed cancel sent no command")
	}
	if _, ok := listCmd().(tui.JobStatusMsg); !ok || counter.n != 1 {
		return item, fmt.Errorf("cancel count %d", counter.n)
	}
	item.Focus = next.Place().Focus
	return item, nil
}

func keyModal(ctx context.Context, session sessionData, node string) (KeyCase, error) {
	item := KeyCase{ID: "KB11", Status: "modal"}
	action, consumed := tui.DispatchAction(tea.KeyPressMsg{Code: 'j', Text: "j"}, tui.KeyContext{Modal: tui.ScopeConfirm, Panel: tui.ScopeList}, tui.ActionAvailability{})
	if !consumed || action == tui.ActionListNext {
		item.FocusError = "modal forwarded the key to the list"
		return item, errors.New(item.FocusError)
	}
	unknown := &unknownReviews{}
	form, err := openReview(ctx, unknown, session, node)
	if err != nil {
		return item, err
	}
	form, err = focusForm(form, "rationale")
	if err != nil {
		return item, err
	}
	form, err = typeForm(form, "unknown path")
	if err != nil {
		return item, err
	}
	form, err = focusForm(form, "save")
	if err != nil {
		return item, err
	}
	var cmd tea.Cmd
	form, cmd = form.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		return item, errors.New("unknown save sent no command")
	}
	commandID := form.CommandID()
	form, err = applyForm(form, cmd)
	if err != nil {
		return item, err
	}
	if !form.Unknown() || form.CommandID() != commandID || form.CommandID() == "" || unknown.calls != 1 {
		return item, fmt.Errorf("unknown %t id %s calls %d", form.Unknown(), form.CommandID(), unknown.calls)
	}
	form, cmd = form.Update(tea.PasteMsg{Content: "again\nagain"})
	if cmd != nil || unknown.calls != 1 || form.CommandID() != commandID || form.Text("rationale") != "unknown path" {
		item.TextLoss = form.Text("rationale")
		return item, fmt.Errorf("paste calls %d text %q", unknown.calls, form.Text("rationale"))
	}
	form, cmd = form.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd != nil || unknown.calls != 1 || form.CommandID() != commandID {
		return item, fmt.Errorf("repeat calls %d", unknown.calls)
	}
	item.TextKept = true
	item.Focus = form.FocusID()
	return item, nil
}

func openReview(ctx context.Context, commands tui.ReviewCommands, session sessionData, node string) (tui.Form, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	return tui.OpenForm(tui.ActionReviewOpen, tui.FormInput{
		Ctx:       ctx,
		Commands:  commands,
		SessionID: engine.SessionID(session.SessionID),
		ActorID:   "t55-human",
		Target:    review.NodeID(node),
		Snapshot:  session.Snapshot,
		Version:   engine.Version(session.Version),
	})
}

func focusForm(form tui.Form, id string) (tui.Form, error) {
	for i := 0; i < 16; i++ {
		if form.FocusID() == id {
			return form, nil
		}
		var cmd tea.Cmd
		form, cmd = form.Update(tea.KeyPressMsg{Code: tea.KeyTab})
		if cmd != nil {
			return form, errors.New("tab issued a command")
		}
	}
	return form, fmt.Errorf("focus stayed on %s", form.FocusID())
}

func typeForm(form tui.Form, text string) (tui.Form, error) {
	for _, r := range text {
		var cmd tea.Cmd
		form, cmd = form.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		if cmd != nil {
			return form, fmt.Errorf("text %q issued a command", string(r))
		}
	}
	return form, nil
}

func applyForm(form tui.Form, cmd tea.Cmd) (tui.Form, error) {
	if cmd == nil {
		return form, errors.New("missing form command")
	}
	msg := cmd()
	var again tea.Cmd
	form, again = form.Update(msg)
	if again != nil {
		return form, errors.New("form result issued another command")
	}
	return form, nil
}

func typeQuery(query tui.QueryOverlay, text string) (tui.QueryOverlay, error) {
	for _, r := range text {
		var cmd tea.Cmd
		query, cmd = query.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		if cmd != nil {
			return query, errors.New("search text issued a command")
		}
	}
	return query, nil
}

func pressNav(nav tui.Navigator, msg tea.KeyPressMsg) (tui.Navigator, error) {
	next, cmd := nav.Update(msg)
	if cmd != nil {
		_ = cmd()
	}
	return next, nil
}

func stepSession(sess tui.Session, msg tea.Msg) (tui.Session, tea.Cmd, error) {
	next, cmd := sess.Update(msg)
	got, ok := next.(tui.Session)
	if !ok {
		return tui.Session{}, nil, errors.New("tui session type")
	}
	return got, cmd, nil
}

func pathIDs(ids []review.NodeID) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = string(id)
	}
	return strings.Join(parts, "/")
}

func surfaceGraph() review.Graph {
	return review.Graph{
		SchemaVersion: "1.0",
		GraphID:       "g-surface",
		Nodes: []review.Node{
			{ID: "a", Type: review.NodeTypeBehavior, Title: "A"},
			{ID: "b", Type: review.NodeTypeBehavior, Title: "B"},
			{ID: "c", Type: review.NodeTypeBehavior, Title: "C"},
			{ID: "d", Type: review.NodeTypeBehavior, Title: "D"},
		},
		Edges: []review.Edge{
			{ID: "ab", FromID: "a", ToID: "b"},
			{ID: "ad", FromID: "a", ToID: "d"},
			{ID: "bc", FromID: "b", ToID: "c"},
			{ID: "ca", FromID: "c", ToID: "a"},
		},
	}
}

type engineReviews struct {
	api      *localapi.Client
	accepted int
}

func (r *engineReviews) RecordDecision(ctx context.Context, cmd engine.DecisionCommand, actor engine.Actor) (engine.CommandResult, error) {
	if err := ctx.Err(); err != nil {
		return engine.CommandResult{}, err
	}
	if r == nil || r.api == nil {
		return engine.CommandResult{}, errors.New("review commands are required")
	}
	if actor.Kind != review.AuthorHuman {
		return engine.CommandResult{}, engine.ErrHumanActorRequired
	}
	version := int64(cmd.ExpectedVersion)
	resp, err := call(ctx, r.api, localapi.Request{
		Op:              localapi.OpCommand,
		Kind:            string(localapi.CommandRecordDecision),
		CommandID:       cmd.CommandID,
		SessionID:       string(cmd.SessionID),
		ExpectedVersion: &version,
		Payload: localapi.DecisionPayload{
			NodeID:        cmd.NodeID,
			Status:        cmd.Status,
			Reason:        cmd.Reason,
			Snapshot:      cmd.Snapshot,
			ObligationIDs: cmd.ObligationIDs,
		},
	})
	if err != nil {
		return engine.CommandResult{}, err
	}
	if resp.Error != nil {
		switch resp.Error.Code {
		case localapi.CodeStaleSnapshot:
			return engine.CommandResult{}, engine.ErrStaleSnapshot
		case localapi.CodeVersionConflict:
			return engine.CommandResult{}, engine.ErrVersionConflict
		default:
			return engine.CommandResult{}, fmt.Errorf("%s: %s", resp.Error.Code, resp.Error.SuggestedAction)
		}
	}
	var data commandData
	if len(resp.Data) > 0 {
		if err := json.Unmarshal(resp.Data, &data); err != nil {
			return engine.CommandResult{}, err
		}
	}
	r.accepted++
	return engine.CommandResult{CommandID: cmd.CommandID, Version: engine.Version(data.Version)}, nil
}

func (r *engineReviews) RecordFeedback(context.Context, engine.FeedbackCommand, engine.Actor) (engine.CommandResult, error) {
	return engine.CommandResult{}, errors.New("feedback is outside this surface")
}

func (r *engineReviews) RequestAnalysis(context.Context, engine.RequestAnalysisCommand) (engine.JobRef, error) {
	return engine.JobRef{}, errors.New("analysis is outside this surface")
}

func (r *engineReviews) LoadSession(ctx context.Context, id engine.SessionID) (engine.SessionAggregate, error) {
	if r == nil || r.api == nil {
		return engine.SessionAggregate{}, errors.New("review commands are required")
	}
	session, err := loadSession(ctx, r.api, string(id), "t55-form-session")
	if err != nil {
		return engine.SessionAggregate{}, err
	}
	agg := engine.SessionAggregate{
		ID:       id,
		Version:  engine.Version(session.Version),
		State:    engine.SessionState(session.State),
		Snapshot: session.Snapshot,
	}
	for _, decision := range session.Decisions {
		agg.Decisions = append(agg.Decisions, engine.DecisionRecord{
			NodeID:   review.NodeID(decision.NodeID),
			Status:   decision.Status,
			Snapshot: decision.Snapshot,
		})
	}
	return agg, nil
}

type unknownReviews struct {
	calls int
}

func (u *unknownReviews) RecordDecision(ctx context.Context, cmd engine.DecisionCommand, actor engine.Actor) (engine.CommandResult, error) {
	if err := ctx.Err(); err != nil {
		return engine.CommandResult{}, err
	}
	if actor.Kind != review.AuthorHuman {
		return engine.CommandResult{}, engine.ErrHumanActorRequired
	}
	u.calls++
	return engine.CommandResult{}, errors.New("dropped")
}

func (u *unknownReviews) RecordFeedback(context.Context, engine.FeedbackCommand, engine.Actor) (engine.CommandResult, error) {
	return engine.CommandResult{}, errors.New("feedback is outside this surface")
}

func (u *unknownReviews) RequestAnalysis(context.Context, engine.RequestAnalysisCommand) (engine.JobRef, error) {
	return engine.JobRef{}, errors.New("analysis is outside this surface")
}

func (u *unknownReviews) LoadSession(context.Context, engine.SessionID) (engine.SessionAggregate, error) {
	return engine.SessionAggregate{}, errors.New("session was not reloaded")
}

type runningWorker struct {
	running bool
}

func (w *runningWorker) Running() bool { return w.running }

type cancelCount struct {
	n int
}

func (c *cancelCount) CancelJob(ctx context.Context, _ engine.JobID) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.n++
	return nil
}

type idleView struct{}

func (idleView) GetView(ctx context.Context, query presentation.ViewQuery) (presentation.ReviewView, error) {
	if err := ctx.Err(); err != nil {
		return presentation.ReviewView{}, err
	}
	return presentation.ReviewView{SessionID: query.SessionID, Lens: query.Lens}, nil
}

const (
	manifestSchema = "1"
	fixtureQ55     = "Q55"
	harnessProfile = "harness16k"
	clauseShown    = "evidenced"
)

// Clause is one requirement the acceptance run actually showed.
type Clause struct {
	ID     string
	Status string
}

// Platform is one supported OS and whether this run executed it.
type Platform struct {
	OS          string
	Executed    bool
	BuildSHA256 string
}

// StageCheckpoint is the T55.3 record of finished checks.
type StageCheckpoint struct {
	StageID    string
	Completed  []string
	Remaining  []string
	NextStage  string
	ParentDone bool
}

// Manifest is the hashed acceptance record for one binary and one fixture.
type Manifest struct {
	SchemaVersion          string
	Stage                  StageCheckpoint
	FixtureID              string
	FixtureNoteSHA256      string
	Profile                string
	Binary                 string
	BuildSHA256            string
	RestartBuildSHA256     string
	SameBinary             bool
	SessionID              string
	RestartSessionID       string
	RepoID                 string
	BaseSHA                string
	AnalyzeHeadSHA         string
	HeadSHA                string
	DirtyContentHash       string
	BranchHeadSHA          string
	HistoricalDecisionHead string
	StaleCode              string
	ExportPath             string
	RestartExportPath      string
	ExportSHA256           string
	RestartExportSHA256    string
	SurfaceExportPath      string
	SurfaceExportSHA256    string
	Denominator            int
	Satisfied              int
	Partial                int
	Missing                int
	Stale                  int
	Waived                 int
	VisitedDistinct        int
	StrictLabel            string
	ReadinessOK            bool
	DeepestLevel           string
	DimensionCount         int
	CheckTypeCount         int
	HighRiskDenominator    int
	GapCount               int
	Surfaces               []SurfaceReading
	Keys                   []KeyCase
	DecisionCount          int
	ReplayDecisions        int
	RestartDecisions       int
	ModelEndpoint          string
	Clauses                []Clause
	Skipped                []string
	Platforms              []Platform
}

type acceptanceExport struct {
	Snapshot acceptanceSnapshot `json:"snapshot"`
	Gaps     []string           `json:"gaps"`
	Coverage acceptanceCoverage `json:"coverage"`
}

type acceptanceSnapshot struct {
	RepoID           string `json:"repoId"`
	BaseSHA          string `json:"baseSha"`
	HeadSHA          string `json:"headSha"`
	DirtyContentHash string `json:"dirtyContentHash"`
}

type acceptanceBreakdown struct {
	Dimension   string `json:"dimension"`
	CheckType   string `json:"checkType"`
	Denominator int    `json:"denominator"`
	Satisfied   int    `json:"satisfied"`
	Partial     int    `json:"partial"`
	Missing     int    `json:"missing"`
	Stale       int    `json:"stale"`
	Waived      int    `json:"waived"`
}

type acceptanceCoverage struct {
	Snapshot            acceptanceSnapshot    `json:"snapshot"`
	Denominator         int                   `json:"denominator"`
	Satisfied           int                   `json:"satisfied"`
	Partial             int                   `json:"partial"`
	Missing             int                   `json:"missing"`
	Stale               int                   `json:"stale"`
	Waived              int                   `json:"waived"`
	StrictCoverageLabel string                `json:"strictCoverageLabel"`
	ReadinessOK         bool                  `json:"readinessOk"`
	VisitedDistinct     int                   `json:"visitedDistinct"`
	DeepestLevel        string                `json:"deepestLevel"`
	ByDimension         []acceptanceBreakdown `json:"byDimension"`
	ByCheckType         []acceptanceBreakdown `json:"byCheckType"`
	HighRisk            acceptanceBreakdown   `json:"highRisk"`
}

// RunAcceptance runs the lifecycle and the surface matrix, then binds their build, snapshot, and coverage hashes.
func RunAcceptance(ctx context.Context, in Input) (Manifest, error) {
	var out Manifest
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if err := validateInput(in); err != nil {
		return out, err
	}
	build, err := hashFile(ctx, in.Binary)
	if err != nil {
		return out, err
	}
	life := nestedInput(in, "life")
	ev, err := RunLifecycle(ctx, life)
	if err != nil {
		return out, err
	}
	if err := bindLifecycle(ev, in, build); err != nil {
		return out, err
	}
	lifeDoc, lifeHash, err := readExport(ctx, ev.ExportPath)
	if err != nil {
		return out, err
	}
	restartDoc, restartHash, err := readExport(ctx, ev.RestartExportPath)
	if err != nil {
		return out, err
	}
	if err := sameWorkflowExport(lifeDoc, restartDoc, ev); err != nil {
		return out, err
	}
	surface := nestedInput(in, "surface")
	mx, err := RunSurfaceMatrix(ctx, surface)
	if err != nil {
		return out, err
	}
	if err := evidenceKeys(mx.Keys); err != nil {
		return out, err
	}
	if mx.DecisionCount != 1 {
		return out, fmt.Errorf("decision count %d", mx.DecisionCount)
	}
	surfaceDoc, surfaceHash, err := readExport(ctx, surface.ExportPath)
	if err != nil {
		return out, err
	}
	if err := readingsMatchExport(mx.Surfaces, surfaceDoc); err != nil {
		return out, err
	}
	platforms, err := hostPlatforms(runtime.GOOS, build)
	if err != nil {
		return out, err
	}
	note := sha256.Sum256([]byte(in.Fixture.Note))
	cov := lifeDoc.Coverage
	out = Manifest{
		SchemaVersion:          manifestSchema,
		Stage:                  StageCheckpoint{StageID: "T55.3", Completed: []string{"build", "snapshot", "export", "requirements"}, Remaining: []string{}, NextStage: "", ParentDone: false},
		FixtureID:              fixtureQ55,
		FixtureNoteSHA256:      hex.EncodeToString(note[:]),
		Profile:                harnessProfile,
		Binary:                 in.Binary,
		BuildSHA256:            build,
		RestartBuildSHA256:     ev.RestartBuildSHA256,
		SameBinary:             ev.SameBinary,
		SessionID:              ev.SessionID,
		RestartSessionID:       ev.RestartSessionID,
		RepoID:                 ev.RepoID,
		BaseSHA:                ev.AnalyzeBaseSHA,
		AnalyzeHeadSHA:         ev.AnalyzeHeadSHA,
		HeadSHA:                ev.NextHeadSHA,
		DirtyContentHash:       lifeDoc.Snapshot.DirtyContentHash,
		BranchHeadSHA:          ev.BranchHeadSHA,
		HistoricalDecisionHead: ev.HistoricalDecisionHead,
		StaleCode:              ev.StaleCode,
		ExportPath:             ev.ExportPath,
		RestartExportPath:      ev.RestartExportPath,
		ExportSHA256:           lifeHash,
		RestartExportSHA256:    restartHash,
		SurfaceExportPath:      surface.ExportPath,
		SurfaceExportSHA256:    surfaceHash,
		Denominator:            cov.Denominator,
		Satisfied:              cov.Satisfied,
		Partial:                cov.Partial,
		Missing:                cov.Missing,
		Stale:                  cov.Stale,
		Waived:                 cov.Waived,
		VisitedDistinct:        cov.VisitedDistinct,
		StrictLabel:            cov.StrictCoverageLabel,
		ReadinessOK:            cov.ReadinessOK,
		DeepestLevel:           cov.DeepestLevel,
		DimensionCount:         len(cov.ByDimension),
		CheckTypeCount:         len(cov.ByCheckType),
		HighRiskDenominator:    cov.HighRisk.Denominator,
		GapCount:               len(lifeDoc.Gaps),
		Surfaces:               mx.Surfaces,
		Keys:                   mx.Keys,
		DecisionCount:          mx.DecisionCount,
		ReplayDecisions:        ev.ReplayDecisions,
		RestartDecisions:       ev.RestartDecisions,
		ModelEndpoint:          ev.ModelEndpoint,
		Clauses: []Clause{
			{ID: "FR01", Status: clauseShown},
			{ID: "FR12", Status: clauseShown},
			{ID: "FR15", Status: clauseShown},
			{ID: "FR20", Status: clauseShown},
			{ID: "FR22", Status: clauseShown},
		},
		Skipped:   []string{},
		Platforms: platforms,
	}
	return out, nil
}

func nestedInput(in Input, name string) Input {
	next := in
	next.Repo = filepath.Join(in.Repo, name)
	next.StateDir = filepath.Join(in.StateDir, name)
	next.ExportPath = filepath.Join(in.ExportPath, name+".json")
	return next
}

func bindLifecycle(ev Evidence, in Input, build string) error {
	if ev.BuildSHA256 != build || ev.RestartBuildSHA256 != build || !ev.SameBinary || ev.Binary != in.Binary {
		return fmt.Errorf("build %s restart %s", ev.BuildSHA256, ev.RestartBuildSHA256)
	}
	if ev.SessionID == "" || ev.RestartSessionID != ev.SessionID || ev.RepoID == "" || ev.AnalyzeBaseSHA == "" || ev.AnalyzeHeadSHA == "" {
		return errors.New("session snapshot is unbound")
	}
	if ev.DecisionNodeID != in.Fixture.DecisionNode || ev.DecisionStatus != engine.DecisionHumanReview || ev.DecisionHeadSHA != ev.AnalyzeHeadSHA {
		return fmt.Errorf("decision %s %s %s", ev.DecisionNodeID, ev.DecisionStatus, ev.DecisionHeadSHA)
	}
	if ev.BranchHeadSHA == "" || ev.BranchHeadSHA == ev.AnalyzeHeadSHA || ev.SessionHeadBeforeSHA != ev.AnalyzeHeadSHA {
		return fmt.Errorf("branch %s session %s", ev.BranchHeadSHA, ev.SessionHeadBeforeSHA)
	}
	if ev.NextHeadSHA != ev.BranchHeadSHA || ev.SessionHeadAfterSHA != ev.NextHeadSHA || ev.ViewHeadSHA != ev.NextHeadSHA || ev.RestartHeadSHA != ev.NextHeadSHA {
		return fmt.Errorf("head next %s view %s restart %s", ev.NextHeadSHA, ev.ViewHeadSHA, ev.RestartHeadSHA)
	}
	if ev.HistoricalDecisionHead != ev.AnalyzeHeadSHA || ev.StaleCode != localapi.CodeStaleSnapshot {
		return fmt.Errorf("history %s stale %s", ev.HistoricalDecisionHead, ev.StaleCode)
	}
	if ev.AnalyzeJobID == "" || !jobTerminal(ev.AnalyzeJobState) || ev.ReanalyzeJobID == "" || ev.ReanalyzeJobID == ev.AnalyzeJobID || !jobTerminal(ev.ReanalyzeJobState) {
		return fmt.Errorf("jobs %s %s and %s %s", ev.AnalyzeJobID, ev.AnalyzeJobState, ev.ReanalyzeJobID, ev.ReanalyzeJobState)
	}
	if ev.RestartDecisions != 1 || ev.ReplayDecisions != 1 {
		return fmt.Errorf("restart decisions %d replay %d", ev.RestartDecisions, ev.ReplayDecisions)
	}
	if ev.FirstInstanceID == "" || ev.RestartInstanceID == "" || ev.FirstInstanceID == ev.RestartInstanceID {
		return fmt.Errorf("instances %s %s", ev.FirstInstanceID, ev.RestartInstanceID)
	}
	if ev.ModelEndpoint != in.Model.URL() {
		return fmt.Errorf("model endpoint %s", ev.ModelEndpoint)
	}
	return loopback(ev.ModelEndpoint)
}

func sameWorkflowExport(life, restart acceptanceExport, ev Evidence) error {
	if life.Snapshot.RepoID != ev.RepoID || life.Snapshot.BaseSHA != ev.AnalyzeBaseSHA || life.Snapshot.HeadSHA != ev.NextHeadSHA {
		return fmt.Errorf("export snapshot %s %s %s", life.Snapshot.RepoID, life.Snapshot.BaseSHA, life.Snapshot.HeadSHA)
	}
	if life.Snapshot.DirtyContentHash != restart.Snapshot.DirtyContentHash {
		return errors.New("restart changed the dirty snapshot hash")
	}
	if restart.Snapshot.HeadSHA != ev.NextHeadSHA || restart.Snapshot.BaseSHA != ev.AnalyzeBaseSHA || restart.Snapshot.RepoID != ev.RepoID {
		return fmt.Errorf("restart snapshot %s %s", restart.Snapshot.BaseSHA, restart.Snapshot.HeadSHA)
	}
	if !sameCoverageDoc(life.Coverage, restart.Coverage) || len(life.Gaps) != len(restart.Gaps) {
		return errors.New("restart coverage differs")
	}
	for i := range life.Gaps {
		if life.Gaps[i] != restart.Gaps[i] {
			return errors.New("restart gaps differ")
		}
	}
	return nil
}

func readingsMatchExport(rows []SurfaceReading, doc acceptanceExport) error {
	if err := matchSurfaces(rows); err != nil {
		return err
	}
	for _, row := range rows {
		cov := doc.Coverage
		if row.Denominator != cov.Denominator || row.VisitedDistinct != cov.VisitedDistinct || row.ReadinessOK != cov.ReadinessOK || row.StrictLabel != cov.StrictCoverageLabel {
			return fmt.Errorf("%s coverage differs from export", row.Surface)
		}
		if row.HeadSHA != "" && row.HeadSHA != doc.Snapshot.HeadSHA {
			return fmt.Errorf("%s head %s export %s", row.Surface, row.HeadSHA, doc.Snapshot.HeadSHA)
		}
		if row.BaseSHA != "" && row.BaseSHA != doc.Snapshot.BaseSHA {
			return fmt.Errorf("%s base %s", row.Surface, row.BaseSHA)
		}
		if row.DecisionStatus != engine.DecisionHumanReview {
			return fmt.Errorf("%s decision %s", row.Surface, row.DecisionStatus)
		}
	}
	return nil
}

func evidenceKeys(keys []KeyCase) error {
	want := []string{"KB01", "KB02", "KB03", "KB04", "KB05", "KB06", "KB07", "KB08", "KB09", "KB10", "KB11"}
	if len(keys) != len(want) {
		return fmt.Errorf("key count %d", len(keys))
	}
	textKept := map[string]bool{}
	for i, key := range keys {
		if key.ID != want[i] || key.Status == "" || key.Focus == "" || key.FocusError != "" || key.TextLoss != "" {
			return fmt.Errorf("key %+v", key)
		}
		textKept[key.ID] = key.TextKept
	}
	if !textKept["KB05"] || !textKept["KB06"] || !textKept["KB07"] || !textKept["KB11"] {
		return errors.New("keyboard text was not kept")
	}
	for _, key := range keys {
		if key.ID == "KB06" && !key.Conflict {
			return errors.New("save did not keep the conflict")
		}
	}
	return nil
}

func hostPlatforms(host, build string) ([]Platform, error) {
	known := []string{"darwin", "linux", "windows"}
	found := false
	out := make([]Platform, 0, len(known))
	for _, name := range known {
		item := Platform{OS: name}
		if name == host {
			item.Executed = true
			item.BuildSHA256 = build
			found = true
		}
		out = append(out, item)
	}
	if !found {
		return nil, fmt.Errorf("host OS %s is outside darwin, linux, and windows", host)
	}
	return out, nil
}

func jobTerminal(state string) bool {
	switch state {
	case string(engine.JobSucceeded), string(engine.JobFailed), string(engine.JobCancelled), string(engine.JobInterrupted):
		return true
	default:
		return false
	}
}

func loopback(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil {
		return err
	}
	if parsed.Hostname() != "127.0.0.1" && parsed.Hostname() != "localhost" {
		return fmt.Errorf("model endpoint %s", raw)
	}
	return nil
}

func sameCoverageDoc(a, b acceptanceCoverage) bool {
	if a.Denominator != b.Denominator || a.Satisfied != b.Satisfied || a.Partial != b.Partial || a.Missing != b.Missing || a.Stale != b.Stale || a.Waived != b.Waived {
		return false
	}
	if a.VisitedDistinct != b.VisitedDistinct || a.ReadinessOK != b.ReadinessOK || a.StrictCoverageLabel != b.StrictCoverageLabel || a.DeepestLevel != b.DeepestLevel {
		return false
	}
	if a.HighRisk != b.HighRisk || len(a.ByDimension) != len(b.ByDimension) || len(a.ByCheckType) != len(b.ByCheckType) {
		return false
	}
	for i := range a.ByDimension {
		if a.ByDimension[i] != b.ByDimension[i] {
			return false
		}
	}
	for i := range a.ByCheckType {
		if a.ByCheckType[i] != b.ByCheckType[i] {
			return false
		}
	}
	if a.Snapshot.HeadSHA != b.Snapshot.HeadSHA || a.Snapshot.BaseSHA != b.Snapshot.BaseSHA || a.Snapshot.DirtyContentHash != b.Snapshot.DirtyContentHash {
		return false
	}
	return true
}

func readExport(ctx context.Context, path string) (acceptanceExport, string, error) {
	var doc acceptanceExport
	if err := ctx.Err(); err != nil {
		return doc, "", err
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return doc, "", err
	}
	if strings.Contains(string(body), "fixture-key") {
		return doc, "", errors.New("export contains the model key")
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		return doc, "", err
	}
	for _, key := range []string{"snapshot", "coverage", "gaps"} {
		if len(raw[key]) == 0 || string(raw[key]) == "null" {
			return doc, "", fmt.Errorf("export missing %s", key)
		}
	}
	var covRaw map[string]json.RawMessage
	if err := json.Unmarshal(raw["coverage"], &covRaw); err != nil {
		return doc, "", err
	}
	for _, key := range []string{"snapshot", "denominator", "satisfied", "partial", "missing", "stale", "waived", "readinessOk", "visitedDistinct", "strictCoverageLabel", "byDimension", "byCheckType", "highRisk"} {
		if len(covRaw[key]) == 0 || string(covRaw[key]) == "null" {
			return doc, "", fmt.Errorf("coverage missing %s", key)
		}
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return doc, "", err
	}
	cov := doc.Coverage
	if cov.Satisfied+cov.Partial+cov.Missing+cov.Stale+cov.Waived != cov.Denominator {
		return doc, "", fmt.Errorf("coverage counts %d/%d", cov.Satisfied+cov.Partial+cov.Missing+cov.Stale+cov.Waived, cov.Denominator)
	}
	if doc.Snapshot.RepoID == "" || doc.Snapshot.BaseSHA == "" || doc.Snapshot.HeadSHA == "" {
		return doc, "", errors.New("export snapshot is unbound")
	}
	if doc.Snapshot.HeadSHA != cov.Snapshot.HeadSHA || doc.Snapshot.BaseSHA != cov.Snapshot.BaseSHA || doc.Snapshot.RepoID != cov.Snapshot.RepoID || doc.Snapshot.DirtyContentHash != cov.Snapshot.DirtyContentHash {
		return doc, "", errors.New("coverage snapshot differs from the export snapshot")
	}
	sum := sha256.Sum256(body)
	return doc, hex.EncodeToString(sum[:]), nil
}
