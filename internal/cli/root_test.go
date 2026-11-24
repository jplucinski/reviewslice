package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const fixtureNote = "fixture claim\nzażółć\n"

func TestCLI(t *testing.T) {
	bin := buildCLI(t)

	t.Run("pipeline", func(t *testing.T) {
		runWorkflow(t, bin, workflowOpt{})
	})
	t.Run("paths_spaces_unicode", func(t *testing.T) {
		runWorkflow(t, bin, workflowOpt{})
	})
	t.Run("noninteractive", func(t *testing.T) {
		runWorkflow(t, bin, workflowOpt{blockStdin: true})
	})
	t.Run("lost_response_replay", func(t *testing.T) {
		runWorkflow(t, bin, workflowOpt{loseFirst: true})
	})
	t.Run("exit_codes", func(t *testing.T) {
		assertExitCodes(t, bin)
	})
	t.Run("serve", func(t *testing.T) {
		assertServe(t, bin)
	})
}

type workflowOpt struct {
	loseFirst  bool
	blockStdin bool
}

type snapshotDoc struct {
	RepoID           string `json:"repoId"`
	BaseSHA          string `json:"baseSha"`
	HeadSHA          string `json:"headSha"`
	DirtyContentHash string `json:"dirtyContentHash"`
}

type analyzeDoc struct {
	SessionID string      `json:"sessionId"`
	JobID     string      `json:"jobId"`
	Version   int64       `json:"version"`
	Snapshot  snapshotDoc `json:"snapshot"`
}

type feedbackDoc struct {
	TargetID string `json:"targetId"`
	Verdict  string `json:"verdict"`
	Comment  string `json:"comment"`
}

type statusDoc struct {
	SessionID string        `json:"sessionId"`
	Version   int64         `json:"version"`
	State     string        `json:"state"`
	JobID     string        `json:"jobId"`
	JobState  string        `json:"jobState"`
	Snapshot  snapshotDoc   `json:"snapshot"`
	Feedback  []feedbackDoc `json:"feedback"`
}

func runWorkflow(t *testing.T, bin string, opt workflowOpt) {
	t.Helper()
	root := t.TempDir()
	repo := filepath.Join(root, "repo zażółć 文件")
	state := filepath.Join(root, "state dir")
	base, head := makeRepo(t, repo)
	env := baseEnv()
	if opt.loseFirst {
		env = append(env, "CHANGEGRAPH_LOSE_FIRST_RESPONSE=1")
	}
	stopWorkerOnCleanup(t, state)

	code, stdout, stderr := runCLI(t, bin, env, opt.blockStdin, 60*time.Second, "init", "--repo", repo, "--state-dir", state)
	if code != 0 {
		t.Fatalf("init exit %d\nstderr:\n%s\nstdout:\n%s\nlog:\n%s", code, stderr, stdout, workerLog(state))
	}
	var opened struct {
		Repo     string `json:"repo"`
		StateDir string `json:"stateDir"`
	}
	mustJSON(t, stdout, &opened)
	if opened.Repo != repo || opened.StateDir != state {
		t.Fatalf("init paths %+v", opened)
	}
	assertNoCredential(t, state, stdout, stderr)

	code, stdout, stderr = runCLI(t, bin, env, opt.blockStdin, 90*time.Second, "analyze", "--repo", repo, "--state-dir", state)
	if code != 0 {
		t.Fatalf("analyze exit %d\nstderr:\n%s\nstdout:\n%s\nlog:\n%s", code, stderr, stdout, workerLog(state))
	}
	var analyzed analyzeDoc
	mustJSON(t, stdout, &analyzed)
	if analyzed.SessionID == "" || analyzed.JobID == "" || analyzed.Version != 1 {
		t.Fatalf("analyze %+v", analyzed)
	}
	if analyzed.Snapshot.RepoID != repo || analyzed.Snapshot.BaseSHA != base || analyzed.Snapshot.HeadSHA != head || analyzed.Snapshot.DirtyContentHash != "" {
		t.Fatalf("snapshot %+v base %s head %s", analyzed.Snapshot, base, head)
	}
	assertNoCredential(t, state, stdout, stderr)

	status := waitJob(t, bin, env, opt.blockStdin, state, analyzed.JobID)
	if status.SessionID != analyzed.SessionID || status.Snapshot != analyzed.Snapshot {
		t.Fatalf("status snapshot %+v", status)
	}
	if status.JobState != "FAILED" {
		t.Fatalf("job state %s, want FAILED from the worker", status.JobState)
	}

	code, stdout, stderr = runCLI(t, bin, env, opt.blockStdin, 60*time.Second,
		"feedback", "--state-dir", state, "--target", "claim-1", "--verdict", "correct", "--comment", "zażółć")
	if code != 0 {
		t.Fatalf("feedback exit %d\nstderr:\n%s\nstdout:\n%s\nlog:\n%s", code, stderr, stdout, workerLog(state))
	}
	assertNoCredential(t, state, stdout, stderr)

	status = mustStatus(t, bin, env, opt.blockStdin, state)
	if status.Version != 2 || len(status.Feedback) != 1 {
		t.Fatalf("feedback replay %+v", status)
	}
	if status.Feedback[0].TargetID != "claim-1" || status.Feedback[0].Verdict != "correct" || status.Feedback[0].Comment != "zażółć" {
		t.Fatalf("feedback record %+v", status.Feedback)
	}
	if status.Snapshot.BaseSHA != base || status.Snapshot.HeadSHA != head {
		t.Fatalf("feedback changed snapshot %+v", status.Snapshot)
	}

	git(t, repo, "checkout", "-b", "other")
	note := filepath.Join(repo, "src", "notes ą.txt")
	if err := os.WriteFile(note, []byte(fixtureNote+"other\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-m", "other")
	moved := strings.TrimSpace(git(t, repo, "rev-parse", "HEAD"))
	if moved == head {
		t.Fatal("branch commit did not move HEAD")
	}
	status = mustStatus(t, bin, env, opt.blockStdin, state)
	if status.Snapshot.BaseSHA != base || status.Snapshot.HeadSHA != head || status.Snapshot.RepoID != repo {
		t.Fatalf("branch rewrite %+v", status.Snapshot)
	}

	outDir := filepath.Join(root, "out dir")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	first := filepath.Join(outDir, "raport.json")
	second := filepath.Join(outDir, "raport-2.json")
	export(t, bin, env, opt.blockStdin, state, first)
	export(t, bin, env, opt.blockStdin, state, second)
	b1, err := os.ReadFile(first)
	if err != nil {
		t.Fatal(err)
	}
	b2, err := os.ReadFile(second)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b1, b2) {
		t.Fatalf("export not deterministic\n%s\n%s", b1, b2)
	}
	if !strings.Contains(string(b1), head) || !strings.Contains(string(b1), base) {
		t.Fatalf("export missing snapshot shas:\n%s", b1)
	}

	code, stdout, stderr = runCLI(t, bin, env, opt.blockStdin, 60*time.Second, "validate", "--state-dir", state, "--file", first)
	if code != 0 {
		t.Fatalf("validate exit %d\nstderr:\n%s\nstdout:\n%s", code, stderr, stdout)
	}

	otherSHA := strings.Repeat("a", len(head))
	if otherSHA == head {
		otherSHA = strings.Repeat("b", len(head))
	}
	tampered := filepath.Join(outDir, "tampered.json")
	if err := os.WriteFile(tampered, []byte(strings.ReplaceAll(string(b1), head, otherSHA)), 0o644); err != nil {
		t.Fatal(err)
	}
	code, _, stderr = runCLI(t, bin, env, opt.blockStdin, 60*time.Second, "validate", "--state-dir", state, "--file", tampered)
	if code != 4 || !strings.Contains(stderr, "ARTIFACT_SHA") || !strings.Contains(stderr, "next:") {
		t.Fatalf("validate mismatch exit %d stderr %s", code, stderr)
	}

	code, _, stderr = runCLI(t, bin, env, opt.blockStdin, 60*time.Second, "resume", "--state-dir", state)
	if code != 1 || !strings.Contains(stderr, "NO_VALID_CHECKPOINT") || !strings.Contains(stderr, "next:") {
		t.Fatalf("resume exit %d stderr %s\nlog:\n%s", code, stderr, workerLog(state))
	}
}

func assertExitCodes(t *testing.T, bin string) {
	t.Helper()
	env := baseEnv()

	code, stdout, stderr := runCLI(t, bin, env, false, 15*time.Second)
	if code != 2 || !strings.Contains(stderr, "next:") {
		t.Fatalf("no args exit %d\nstderr:\n%s\nstdout:\n%s", code, stderr, stdout)
	}

	code, stdout, stderr = runCLI(t, bin, env, false, 15*time.Second, "no-such-command")
	if code != 2 {
		t.Fatalf("unknown exit %d\nstderr:\n%s\nstdout:\n%s", code, stderr, stdout)
	}

	code, stdout, stderr = runCLI(t, bin, env, false, 15*time.Second, "--help")
	if code != 0 {
		t.Fatalf("help exit %d\n%s", code, stderr)
	}
	for _, name := range []string{"init", "analyze", "status", "resume", "export", "validate", "feedback", "serve", "mcp", "doctor"} {
		if !strings.Contains(stdout, name) {
			t.Fatalf("help missing %s\n%s", name, stdout)
		}
	}

	code, stdout, stderr = runCLI(t, bin, env, false, 15*time.Second, "version")
	if code != 0 || !strings.Contains(stdout, "0.0.0-dev") {
		t.Fatalf("version exit %d stdout %q stderr %s", code, stdout, stderr)
	}

	mcpState := filepath.Join(t.TempDir(), "mcp-state")
	stopWorkerOnCleanup(t, mcpState)
	code, stdout, stderr = runCLI(t, bin, env, false, 15*time.Second, "mcp", "--state-dir", mcpState)
	if code != 0 || strings.Contains(stderr, "NOT_AVAILABLE") || !strings.Contains(stderr, "mcp-stderr") {
		t.Fatalf("mcp exit %d stderr %s", code, stderr)
	}
	assertNoCredential(t, mcpState, stdout, stderr)
	code, _, stderr = runCLI(t, bin, env, false, 15*time.Second, "doctor")
	if code != 3 || !strings.Contains(stderr, "NOT_AVAILABLE") || !strings.Contains(stderr, "next:") {
		t.Fatalf("doctor exit %d stderr %s", code, stderr)
	}

	empty := t.TempDir()
	code, _, stderr = runCLI(t, bin, env, false, 20*time.Second, "init", "--repo", empty, "--state-dir", filepath.Join(t.TempDir(), "state"))
	if code != 1 || !strings.Contains(stderr, "NOT_A_REPOSITORY") || !strings.Contains(stderr, "next:") {
		t.Fatalf("init non-repo exit %d stderr %s", code, stderr)
	}

	code, _, stderr = runCLI(t, bin, env, false, 20*time.Second, "status", "--state-dir", t.TempDir())
	if code != 1 || !strings.Contains(stderr, "SESSION_NOT_FOUND") || !strings.Contains(stderr, "next:") {
		t.Fatalf("status missing exit %d stderr %s", code, stderr)
	}

	code, _, stderr = runCLI(t, bin, env, false, 15*time.Second, "feedback", "--state-dir", t.TempDir())
	if code != 2 {
		t.Fatalf("feedback usage exit %d stderr %s", code, stderr)
	}
}

func assertServe(t *testing.T, bin string) {
	t.Helper()
	state := filepath.Join(t.TempDir(), "serve state")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "serve", "--state-dir", state)
	cmd.Env = baseEnv()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	timer := time.NewTimer(20 * time.Second)
	defer timer.Stop()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		if _, err := os.Stat(filepath.Join(state, "discovery.json")); err == nil {
			cancel()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("serve did not exit after cancel")
			}
			return
		}
		select {
		case err := <-done:
			t.Fatalf("serve exited: %v\nstderr:\n%s\nstdout:\n%s\nlog:\n%s", err, stderr.String(), stdout.String(), workerLog(state))
		case <-timer.C:
			cancel()
			<-done
			t.Fatalf("serve did not publish discovery\nstderr:\n%s\nstdout:\n%s\nlog:\n%s", stderr.String(), stdout.String(), workerLog(state))
		case <-ticker.C:
		}
	}
}

func export(t *testing.T, bin string, env []string, block bool, state, path string) {
	t.Helper()
	code, stdout, stderr := runCLI(t, bin, env, block, 60*time.Second, "export", "--state-dir", state, "--format", "json", "--output", path)
	if code != 0 {
		t.Fatalf("export exit %d\nstderr:\n%s\nstdout:\n%s\nlog:\n%s", code, stderr, stdout, workerLog(state))
	}
}

func waitJob(t *testing.T, bin string, env []string, block bool, state, jobID string) statusDoc {
	t.Helper()
	deadline := time.Now().Add(25 * time.Second)
	var last statusDoc
	for time.Now().Before(deadline) {
		last = mustStatus(t, bin, env, block, state)
		if last.JobID != jobID {
			t.Fatalf("job id %s want %s", last.JobID, jobID)
		}
		switch last.JobState {
		case "FAILED", "SUCCEEDED", "CANCELLED", "INTERRUPTED":
			return last
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("job stayed %s\nlog:\n%s", last.JobState, workerLog(state))
	return last
}

func mustStatus(t *testing.T, bin string, env []string, block bool, state string) statusDoc {
	t.Helper()
	code, stdout, stderr := runCLI(t, bin, env, block, 30*time.Second, "status", "--state-dir", state)
	if code != 0 {
		t.Fatalf("status exit %d\nstderr:\n%s\nstdout:\n%s\nlog:\n%s", code, stderr, stdout, workerLog(state))
	}
	var doc statusDoc
	mustJSON(t, stdout, &doc)
	assertNoCredential(t, state, stdout, stderr)
	return doc
}

func mustJSON(t *testing.T, raw string, dst any) {
	t.Helper()
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), dst); err != nil {
		t.Fatalf("json: %v\n%s", err, raw)
	}
}

func makeRepo(t *testing.T, repo string) (base, head string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(repo, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	note := filepath.Join(repo, "src", "notes ą.txt")
	if err := os.WriteFile(note, []byte(fixtureNote), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "init")
	git(t, repo, "config", "user.email", "cli@example.com")
	git(t, repo, "config", "user.name", "cli")
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-m", "base")
	base = strings.TrimSpace(git(t, repo, "rev-parse", "HEAD"))
	if err := os.WriteFile(note, []byte(fixtureNote+"head\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-m", "head")
	head = strings.TrimSpace(git(t, repo, "rev-parse", "HEAD"))
	if base == "" || head == "" || base == head {
		t.Fatalf("fixture shas base %q head %q", base, head)
	}
	return base, head
}

func git(t *testing.T, repo string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

func runCLI(t *testing.T, bin string, env []string, blockStdin bool, timeout time.Duration, args ...string) (int, string, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = env
	if blockStdin {
		// An *os.File stdin is inherited. Wait does not copy it, so an
		// unused open pipe cannot deadlock the parent. A command that
		// reads stdin blocks until the deadline.
		pr, pw, pipeErr := os.Pipe()
		if pipeErr != nil {
			t.Fatal(pipeErr)
		}
		cmd.Stdin = pr
		defer pr.Close()
		defer pw.Close()
	} else {
		devNull, devNullErr := os.Open(os.DevNull)
		if devNullErr != nil {
			t.Fatal(devNullErr)
		}
		cmd.Stdin = devNull
		defer devNull.Close()
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		t.Fatalf("timeout %s\nstderr:\n%s\nstdout:\n%s", strings.Join(args, " "), stderr.String(), stdout.String())
	}
	if err == nil {
		return 0, stdout.String(), stderr.String()
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode(), stdout.String(), stderr.String()
	}
	t.Fatalf("run %s: %v\nstderr:\n%s", strings.Join(args, " "), err, stderr.String())
	return 1, stdout.String(), stderr.String()
}

func baseEnv(extra ...string) []string {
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
	return append(env, extra...)
}

func assertNoCredential(t *testing.T, dir, stdout, stderr string) {
	t.Helper()
	for _, name := range []string{"human.token", "agent.token"} {
		body, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		token := strings.TrimSpace(string(body))
		if token == "" {
			continue
		}
		if strings.Contains(stdout, token) || strings.Contains(stderr, token) {
			t.Fatalf("%s leaked into CLI output", name)
		}
	}
}

func stopWorkerOnCleanup(t *testing.T, dir string) {
	t.Helper()
	t.Cleanup(func() {
		body, err := os.ReadFile(filepath.Join(dir, "discovery.json"))
		if err != nil {
			return
		}
		var doc struct {
			PID int `json:"pid"`
		}
		if json.Unmarshal(body, &doc) != nil || doc.PID <= 1 {
			return
		}
		proc, err := os.FindProcess(doc.PID)
		if err != nil {
			return
		}
		_ = proc.Kill()
	})
}

func workerLog(dir string) string {
	body, err := os.ReadFile(filepath.Join(dir, "worker.log"))
	if err != nil {
		return ""
	}
	return string(body)
}

func buildCLI(t *testing.T) string {
	t.Helper()
	root := moduleRoot(t)
	bin := filepath.Join(t.TempDir(), "changegraph.exe")
	cmd := exec.Command("go", "build", "-o", bin, "./cmd/changegraph")
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("build cli: %v\n%s", err, out)
	}
	return bin
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("no caller")
	}
	dir := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err != nil {
		t.Fatal(err)
	}
	return dir
}
