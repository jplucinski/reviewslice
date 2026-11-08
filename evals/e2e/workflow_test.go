package e2e_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jedrz/changegraph/evals/e2e"
	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/transport/localapi"
)

const fixtureNote = "fixture claim\nzażółć\n"

func TestT55Stage1(t *testing.T) {
	bin := buildBinary(t)
	boundary := newFakeModel(t)
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	state := filepath.Join(root, "state")
	exportPath := filepath.Join(root, "out", "report.json")

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	ev, err := e2e.RunLifecycle(ctx, e2e.Input{
		Binary:     bin,
		Repo:       repo,
		StateDir:   state,
		ExportPath: exportPath,
		Model:      boundary,
		Fixture: e2e.Fixture{
			Note:           fixtureNote,
			DecisionNode:   "claim-lifecycle",
			DecisionReason: "recorded on the analyzed head",
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	absRepo, err := filepath.Abs(repo)
	if err != nil {
		t.Fatal(err)
	}
	absRepo = filepath.Clean(absRepo)
	if ev.Binary != bin || !ev.SameBinary || ev.BuildSHA256 == "" || ev.BuildSHA256 != ev.RestartBuildSHA256 {
		t.Fatalf("build %+v", ev)
	}
	if ev.SessionID == "" || ev.RestartSessionID != ev.SessionID {
		t.Fatalf("session %s restart %s", ev.SessionID, ev.RestartSessionID)
	}
	if ev.RepoID != absRepo || ev.AnalyzeBaseSHA == "" || ev.AnalyzeHeadSHA == "" {
		t.Fatalf("snapshot repo %s base %s head %s", ev.RepoID, ev.AnalyzeBaseSHA, ev.AnalyzeHeadSHA)
	}
	if !terminalJob(ev.AnalyzeJobState) || ev.AnalyzeJobID == "" {
		t.Fatalf("analyze job %s %s", ev.AnalyzeJobID, ev.AnalyzeJobState)
	}
	if ev.DecisionNodeID != "claim-lifecycle" || ev.DecisionStatus != engine.DecisionHumanReview || ev.DecisionHeadSHA != ev.AnalyzeHeadSHA {
		t.Fatalf("decision node %s status %s head %s", ev.DecisionNodeID, ev.DecisionStatus, ev.DecisionHeadSHA)
	}
	if ev.BranchHeadSHA == "" || ev.BranchHeadSHA == ev.AnalyzeHeadSHA || ev.SessionHeadBeforeSHA != ev.AnalyzeHeadSHA {
		t.Fatalf("branch %s session before %s analyzed %s", ev.BranchHeadSHA, ev.SessionHeadBeforeSHA, ev.AnalyzeHeadSHA)
	}
	if ev.NextHeadSHA != ev.BranchHeadSHA || ev.SessionHeadAfterSHA != ev.NextHeadSHA {
		t.Fatalf("next %s session %s", ev.NextHeadSHA, ev.SessionHeadAfterSHA)
	}
	if ev.HistoricalDecisionHead != ev.AnalyzeHeadSHA || ev.StaleCode != localapi.CodeStaleSnapshot {
		t.Fatalf("history %s stale %s", ev.HistoricalDecisionHead, ev.StaleCode)
	}
	if ev.ReanalyzeJobID == "" || ev.ReanalyzeJobID == ev.AnalyzeJobID || !terminalJob(ev.ReanalyzeJobState) {
		t.Fatalf("reanalyze %s %s first %s", ev.ReanalyzeJobID, ev.ReanalyzeJobState, ev.AnalyzeJobID)
	}
	if ev.ViewHeadSHA != ev.NextHeadSHA {
		t.Fatalf("view head %s", ev.ViewHeadSHA)
	}
	body, err := os.ReadFile(ev.ExportPath)
	if err != nil {
		t.Fatal(err)
	}
	restartBody, err := os.ReadFile(ev.RestartExportPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), ev.NextHeadSHA) || !strings.Contains(string(restartBody), ev.NextHeadSHA) || strings.Contains(string(body), "fixture-key") {
		t.Fatalf("export missing the new head or contains the model key:\n%s\n%s", body, restartBody)
	}
	if ev.RestartHeadSHA != ev.NextHeadSHA || ev.RestartDecisions != 1 || ev.ReplayDecisions != 1 {
		t.Fatalf("restart head %s decisions %d replay %d", ev.RestartHeadSHA, ev.RestartDecisions, ev.ReplayDecisions)
	}
	if ev.FirstInstanceID == "" || ev.RestartInstanceID == "" || ev.FirstInstanceID == ev.RestartInstanceID {
		t.Fatalf("instances %s -> %s", ev.FirstInstanceID, ev.RestartInstanceID)
	}
	endpoint, err := url.Parse(ev.ModelEndpoint)
	if err != nil {
		t.Fatal(err)
	}
	if endpoint.Hostname() != "127.0.0.1" && endpoint.Hostname() != "localhost" {
		t.Fatalf("model endpoint %s", ev.ModelEndpoint)
	}
	if ev.ModelEndpoint != boundary.URL() || ev.ModelCalls != boundary.Calls() {
		t.Fatalf("model calls %d boundary %d", ev.ModelCalls, boundary.Calls())
	}
}

func TestT55Stage2(t *testing.T) {
	bin := buildBinary(t)
	boundary := newFakeModel(t)
	root := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	mx, err := e2e.RunSurfaceMatrix(ctx, e2e.Input{
		Binary:     bin,
		Repo:       filepath.Join(root, "repo"),
		StateDir:   filepath.Join(root, "state"),
		ExportPath: filepath.Join(root, "out", "surface.json"),
		Model:      boundary,
		Fixture: e2e.Fixture{
			Note:           fixtureNote,
			DecisionNode:   "claim-surface",
			DecisionReason: "keyboard save",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(mx.Surfaces) != 3 {
		t.Fatalf("surfaces %d", len(mx.Surfaces))
	}
	got := map[string]e2e.SurfaceReading{}
	for _, row := range mx.Surfaces {
		got[row.Surface] = row
	}
	cli, tuiReading, mcpReading := got["cli"], got["tui"], got["mcp"]
	if cli.SessionID == "" || cli.SessionID != tuiReading.SessionID || cli.SessionID != mcpReading.SessionID {
		t.Fatalf("sessions cli %s tui %s mcp %s", cli.SessionID, tuiReading.SessionID, mcpReading.SessionID)
	}
	if cli.HeadSHA == "" || cli.BaseSHA == "" || cli.HeadSHA != tuiReading.HeadSHA || cli.BaseSHA != tuiReading.BaseSHA {
		t.Fatalf("snapshot cli %s/%s tui %s/%s", cli.BaseSHA, cli.HeadSHA, tuiReading.BaseSHA, tuiReading.HeadSHA)
	}
	if cli.Denominator != tuiReading.Denominator || cli.Denominator != mcpReading.Denominator || cli.ReadinessOK != tuiReading.ReadinessOK || cli.ReadinessOK != mcpReading.ReadinessOK || cli.VisitedDistinct != tuiReading.VisitedDistinct || cli.VisitedDistinct != mcpReading.VisitedDistinct || cli.StrictLabel != tuiReading.StrictLabel || cli.StrictLabel != mcpReading.StrictLabel {
		t.Fatalf("coverage cli %+v tui %+v mcp %+v", cli, tuiReading, mcpReading)
	}
	if cli.DecisionStatus != engine.DecisionHumanReview || tuiReading.DecisionStatus != cli.DecisionStatus || mcpReading.DecisionStatus != cli.DecisionStatus {
		t.Fatalf("decision cli %s tui %s mcp %s", cli.DecisionStatus, tuiReading.DecisionStatus, mcpReading.DecisionStatus)
	}
	if !terminalJob(cli.JobState) || mcpReading.CommandStatus != "HUMAN_ACTOR_REQUIRED" {
		t.Fatalf("job %s mcp %s", cli.JobState, mcpReading.CommandStatus)
	}
	want := []string{"KB01", "KB02", "KB03", "KB04", "KB05", "KB06", "KB07", "KB08", "KB09", "KB10", "KB11"}
	if len(mx.Keys) != len(want) {
		t.Fatalf("keys %d", len(mx.Keys))
	}
	for i, id := range want {
		key := mx.Keys[i]
		if key.ID != id || key.Status == "" || key.Focus == "" || key.FocusError != "" || key.TextLoss != "" {
			t.Fatalf("key %+v", key)
		}
	}
	if !mx.Keys[4].TextKept || !mx.Keys[5].Conflict || !mx.Keys[5].TextKept || !mx.Keys[6].TextKept || !mx.Keys[10].TextKept {
		t.Fatalf("text %+v %+v %+v %+v", mx.Keys[4], mx.Keys[5], mx.Keys[6], mx.Keys[10])
	}
}

func TestT55Stage3(t *testing.T) {
	assertAcceptance(t, acceptFixture(t))
}

func TestWorkflow(t *testing.T) {
	t.Run("missing_boundary", func(t *testing.T) {
		_, err := e2e.RunAcceptance(context.Background(), e2e.Input{
			Binary: "bin", Repo: "repo", StateDir: "state", ExportPath: "out",
			Fixture: e2e.Fixture{Note: fixtureNote, DecisionNode: "claim"},
		})
		if err == nil {
			t.Fatal("missing boundary returned a manifest")
		}
	})
	t.Run("cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := e2e.RunAcceptance(ctx, e2e.Input{
			Binary: "bin", Repo: "repo", StateDir: "state", ExportPath: "out",
			Model:   stubBoundary{},
			Fixture: e2e.Fixture{Note: fixtureNote, DecisionNode: "claim"},
		})
		if err == nil {
			t.Fatal("cancelled run returned a manifest")
		}
	})
	t.Run("empty_fixture", func(t *testing.T) {
		_, err := e2e.RunAcceptance(context.Background(), e2e.Input{
			Binary: "bin", Repo: "repo", StateDir: "state", ExportPath: "out",
			Model:   stubBoundary{},
			Fixture: e2e.Fixture{DecisionNode: "claim"},
		})
		if err == nil {
			t.Fatal("empty fixture returned a manifest")
		}
	})
	t.Run("acceptance", func(t *testing.T) {
		assertAcceptance(t, acceptFixture(t))
	})
}

type stubBoundary struct{}

func (stubBoundary) URL() string { return "http://127.0.0.1:9" }

func (stubBoundary) Calls() int { return 0 }

func acceptFixture(t *testing.T) e2e.Manifest {
	t.Helper()
	bin := buildBinary(t)
	boundary := newFakeModel(t)
	root := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	manifest, err := e2e.RunAcceptance(ctx, e2e.Input{
		Binary:     bin,
		Repo:       filepath.Join(root, "repo"),
		StateDir:   filepath.Join(root, "state"),
		ExportPath: filepath.Join(root, "out"),
		Model:      boundary,
		Fixture: e2e.Fixture{
			Note:           fixtureNote,
			DecisionNode:   "claim-accept",
			DecisionReason: "accepted on the analyzed head",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if manifest.ModelEndpoint != boundary.URL() {
		t.Fatalf("model endpoint %s", manifest.ModelEndpoint)
	}
	return manifest
}

func assertAcceptance(t *testing.T, m e2e.Manifest) {
	t.Helper()
	if m.SchemaVersion != "1" || m.FixtureID != "Q55" || m.Profile != "harness16k" {
		t.Fatalf("manifest %+v", m.Stage)
	}
	note := sha256.Sum256([]byte(fixtureNote))
	if m.FixtureNoteSHA256 != hex.EncodeToString(note[:]) {
		t.Fatalf("fixture hash %s", m.FixtureNoteSHA256)
	}
	if m.Stage.StageID != "T55.3" || m.Stage.ParentDone || m.Stage.NextStage != "" || len(m.Stage.Remaining) != 0 {
		t.Fatalf("checkpoint %+v", m.Stage)
	}
	wantDone := []string{"build", "snapshot", "export", "requirements"}
	if len(m.Stage.Completed) != len(wantDone) {
		t.Fatalf("completed %v", m.Stage.Completed)
	}
	for i, id := range wantDone {
		if m.Stage.Completed[i] != id {
			t.Fatalf("completed %v", m.Stage.Completed)
		}
	}
	if m.BuildSHA256 == "" || m.BuildSHA256 != fileSHA(t, m.Binary) || m.RestartBuildSHA256 != m.BuildSHA256 || !m.SameBinary {
		t.Fatalf("build %s file %s", m.BuildSHA256, fileSHA(t, m.Binary))
	}
	if m.ExportSHA256 != fileSHA(t, m.ExportPath) || m.RestartExportSHA256 != fileSHA(t, m.RestartExportPath) || m.SurfaceExportSHA256 != fileSHA(t, m.SurfaceExportPath) {
		t.Fatal("export hash differs from the file")
	}
	life := parseExport(t, m.ExportPath)
	restart := parseExport(t, m.RestartExportPath)
	if life.Snapshot.RepoID != m.RepoID || life.Snapshot.BaseSHA != m.BaseSHA || life.Snapshot.HeadSHA != m.HeadSHA || life.Snapshot.DirtyContentHash != m.DirtyContentHash {
		t.Fatalf("snapshot %+v manifest %s %s %s dirty %q", life.Snapshot, m.RepoID, m.BaseSHA, m.HeadSHA, m.DirtyContentHash)
	}
	if m.DirtyContentHash != "" || m.AnalyzeHeadSHA == "" || m.AnalyzeHeadSHA == m.BranchHeadSHA || m.HistoricalDecisionHead != m.AnalyzeHeadSHA || m.HeadSHA != m.BranchHeadSHA {
		t.Fatalf("heads analyze %s branch %s history %s current %s dirty %q", m.AnalyzeHeadSHA, m.BranchHeadSHA, m.HistoricalDecisionHead, m.HeadSHA, m.DirtyContentHash)
	}
	if restart.Snapshot != life.Snapshot || len(restart.Gaps) != len(life.Gaps) || !sameCoverageCheck(life.Coverage, restart.Coverage) {
		t.Fatal("restart export differs")
	}
	cov := life.Coverage
	if cov.Satisfied+cov.Partial+cov.Missing+cov.Stale+cov.Waived != cov.Denominator {
		t.Fatalf("coverage identity %+v", cov)
	}
	if m.Denominator != cov.Denominator || m.Satisfied != cov.Satisfied || m.Partial != cov.Partial || m.Missing != cov.Missing || m.Stale != cov.Stale || m.Waived != cov.Waived || m.VisitedDistinct != cov.VisitedDistinct || m.StrictLabel != cov.StrictCoverageLabel || m.ReadinessOK != cov.ReadinessOK || m.DeepestLevel != cov.DeepestLevel || m.DimensionCount != len(cov.ByDimension) || m.CheckTypeCount != len(cov.ByCheckType) || m.HighRiskDenominator != cov.HighRisk.Denominator || m.GapCount != len(life.Gaps) {
		t.Fatalf("manifest coverage %+v export %+v gaps %d", m, cov, len(life.Gaps))
	}
	if len(m.Surfaces) != 3 || m.DecisionCount != 1 || m.RestartDecisions != 1 || m.ReplayDecisions != 1 || m.SessionID == "" || m.RestartSessionID != m.SessionID {
		t.Fatalf("session %s decisions %d replay %d surfaces %d", m.SessionID, m.RestartDecisions, m.ReplayDecisions, len(m.Surfaces))
	}
	if m.StaleCode != localapi.CodeStaleSnapshot {
		t.Fatalf("stale %s", m.StaleCode)
	}
	want := []string{"FR01", "FR12", "FR15", "FR20", "FR22"}
	if len(m.Clauses) != len(want) || len(m.Skipped) != 0 {
		t.Fatalf("clauses %+v skipped %v", m.Clauses, m.Skipped)
	}
	for i, id := range want {
		if m.Clauses[i].ID != id || m.Clauses[i].Status != "evidenced" {
			t.Fatalf("clause %+v", m.Clauses[i])
		}
	}
	executed := 0
	if len(m.Platforms) != 3 {
		t.Fatalf("platforms %+v", m.Platforms)
	}
	for _, platform := range m.Platforms {
		if platform.Executed {
			executed++
			if platform.OS != runtime.GOOS || platform.BuildSHA256 != m.BuildSHA256 {
				t.Fatalf("platform %+v", platform)
			}
			continue
		}
		if platform.BuildSHA256 != "" {
			t.Fatalf("unrun platform %+v", platform)
		}
	}
	if executed != 1 {
		t.Fatalf("executed platforms %d", executed)
	}
	endpoint, err := url.Parse(m.ModelEndpoint)
	if err != nil {
		t.Fatal(err)
	}
	if endpoint.Hostname() != "127.0.0.1" && endpoint.Hostname() != "localhost" {
		t.Fatalf("model endpoint %s", m.ModelEndpoint)
	}
	surface := parseExport(t, m.SurfaceExportPath)
	got := map[string]e2e.SurfaceReading{}
	for _, row := range m.Surfaces {
		got[row.Surface] = row
		if row.SessionID == "" || row.DecisionStatus != engine.DecisionHumanReview || row.Denominator != surface.Coverage.Denominator || row.VisitedDistinct != surface.Coverage.VisitedDistinct || row.ReadinessOK != surface.Coverage.ReadinessOK || row.StrictLabel != surface.Coverage.StrictCoverageLabel {
			t.Fatalf("surface %+v", row)
		}
	}
	if got["cli"].SessionID != got["tui"].SessionID || got["cli"].SessionID != got["mcp"].SessionID {
		t.Fatalf("surfaces %+v", got)
	}
	if got["mcp"].CommandStatus != "HUMAN_ACTOR_REQUIRED" {
		t.Fatalf("mcp %s", got["mcp"].CommandStatus)
	}
	ids := []string{"KB01", "KB02", "KB03", "KB04", "KB05", "KB06", "KB07", "KB08", "KB09", "KB10", "KB11"}
	if len(m.Keys) != len(ids) {
		t.Fatalf("keys %d", len(m.Keys))
	}
	for i, id := range ids {
		key := m.Keys[i]
		if key.ID != id || key.Focus == "" || key.FocusError != "" || key.TextLoss != "" {
			t.Fatalf("key %+v", key)
		}
	}
	if !m.Keys[4].TextKept || !m.Keys[5].Conflict || !m.Keys[5].TextKept || !m.Keys[6].TextKept || !m.Keys[10].TextKept {
		t.Fatalf("text %+v %+v %+v %+v", m.Keys[4], m.Keys[5], m.Keys[6], m.Keys[10])
	}
}

func sameCoverageCheck(a, b coverageCheck) bool {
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
	return a.Snapshot == b.Snapshot
}

func fileSHA(t *testing.T, path string) string {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

func parseExport(t *testing.T, path string) exportCheck {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), "fixture-key") {
		t.Fatal("export contains the model key")
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"snapshot", "coverage", "gaps"} {
		if len(raw[key]) == 0 || string(raw[key]) == "null" {
			t.Fatalf("export missing %s", key)
		}
	}
	var covRaw map[string]json.RawMessage
	if err := json.Unmarshal(raw["coverage"], &covRaw); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"byDimension", "byCheckType", "highRisk", "denominator", "satisfied", "visitedDistinct"} {
		if len(covRaw[key]) == 0 || string(covRaw[key]) == "null" {
			t.Fatalf("coverage missing %s", key)
		}
	}
	var doc exportCheck
	if err := json.Unmarshal(body, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

type exportCheck struct {
	Snapshot snapshotCheck `json:"snapshot"`
	Gaps     []string      `json:"gaps"`
	Coverage coverageCheck `json:"coverage"`
}

type snapshotCheck struct {
	RepoID           string `json:"repoId"`
	BaseSHA          string `json:"baseSha"`
	HeadSHA          string `json:"headSha"`
	DirtyContentHash string `json:"dirtyContentHash"`
}

type breakdownCheck struct {
	Denominator int `json:"denominator"`
	Satisfied   int `json:"satisfied"`
	Partial     int `json:"partial"`
	Missing     int `json:"missing"`
	Stale       int `json:"stale"`
	Waived      int `json:"waived"`
}

type coverageCheck struct {
	Snapshot            snapshotCheck    `json:"snapshot"`
	Denominator         int              `json:"denominator"`
	Satisfied           int              `json:"satisfied"`
	Partial             int              `json:"partial"`
	Missing             int              `json:"missing"`
	Stale               int              `json:"stale"`
	Waived              int              `json:"waived"`
	StrictCoverageLabel string           `json:"strictCoverageLabel"`
	ReadinessOK         bool             `json:"readinessOk"`
	VisitedDistinct     int              `json:"visitedDistinct"`
	DeepestLevel        string           `json:"deepestLevel"`
	ByDimension         []breakdownCheck `json:"byDimension"`
	ByCheckType         []breakdownCheck `json:"byCheckType"`
	HighRisk            breakdownCheck   `json:"highRisk"`
}

func terminalJob(state string) bool {
	switch state {
	case string(engine.JobSucceeded), string(engine.JobFailed), string(engine.JobCancelled), string(engine.JobInterrupted):
		return true
	default:
		return false
	}
}

type fakeModel struct {
	srv   *httptest.Server
	calls atomic.Int32
}

func newFakeModel(t *testing.T) *fakeModel {
	t.Helper()
	fake := &fakeModel{}
	fake.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fake.calls.Add(1)
		_, _ = io.Copy(io.Discard, r.Body)
		_ = r.Body.Close()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"fixture","choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`))
	}))
	t.Cleanup(fake.srv.Close)
	return fake
}

func (f *fakeModel) URL() string { return f.srv.URL }

func (f *fakeModel) Calls() int { return int(f.calls.Load()) }

func buildBinary(t *testing.T) string {
	t.Helper()
	name := "changegraph"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	bin := filepath.Join(t.TempDir(), name)
	cmd := exec.Command("go", "build", "-o", bin, "./cmd/changegraph")
	cmd.Dir = moduleRoot(t)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	return bin
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("no caller")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatal(err)
	}
	return root
}
