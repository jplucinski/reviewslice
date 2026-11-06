package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jedrz/changegraph/internal/cli"
)

const (
	currentHead = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	priorHead   = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
)

func TestSnapshotGate(t *testing.T) {
	t.Run("current_head", func(t *testing.T) {
		body := gateReport(t, currentHead, nil, true)
		got := runGate(t, body, currentHead)
		if got.Exit != 0 || got.Code != "OK" {
			t.Fatalf("exit %d code %s", got.Exit, got.Code)
		}
		if got.ReportHead != currentHead || got.HeadSHA != currentHead {
			t.Fatalf("heads report %s checked %s", got.ReportHead, got.HeadSHA)
		}
		if got.PolicyVersion != "policy-2026.1" {
			t.Fatalf("policy %s", got.PolicyVersion)
		}
	})

	t.Run("previous_head", func(t *testing.T) {
		body := gateReport(t, priorHead, []string{"missing:1"}, true)
		got := runGate(t, body, currentHead)
		if got.Exit != 5 || got.Code != "SNAPSHOT_MISMATCH" {
			t.Fatalf("exit %d code %s", got.Exit, got.Code)
		}
		if got.ReportHead != priorHead || got.HeadSHA != currentHead {
			t.Fatalf("heads report %s checked %s", got.ReportHead, got.HeadSHA)
		}
		if len(got.Waivers) != 1 || got.Waivers[0].ID != "w-risk" {
			t.Fatalf("waiver %+v", got.Waivers)
		}
	})

	t.Run("policy_gap", func(t *testing.T) {
		body := gateReport(t, currentHead, []string{"missing:2", "partial:1"}, false)
		got := runGate(t, body, currentHead)
		if got.Exit != 3 || got.Code != "POLICY_GAP" {
			t.Fatalf("exit %d code %s", got.Exit, got.Code)
		}
		if len(got.Gaps) != 2 || got.Gaps[0] != "missing:2" {
			t.Fatalf("gaps %+v", got.Gaps)
		}
	})

	t.Run("waiver_visible", func(t *testing.T) {
		body := gateReport(t, currentHead, nil, true)
		got := runGate(t, body, currentHead)
		if got.Exit != 0 {
			t.Fatalf("exit %d", got.Exit)
		}
		if len(got.Waivers) != 1 {
			t.Fatalf("waivers %+v", got.Waivers)
		}
		w := got.Waivers[0]
		if w.ID != "w-risk" || w.Status != "waived" || w.Summary != "accepted residual risk" {
			t.Fatalf("waiver %+v", w)
		}
	})

	t.Run("read_only", func(t *testing.T) {
		body := gateReport(t, currentHead, nil, true)
		spy := &recordingPublisher{}
		before := append([]byte(nil), body...)
		got, err := cli.ValidateSnapshot(context.Background(), cli.SnapshotGateInput{
			Report:  body,
			HeadSHA: currentHead,
			Mutator: spy,
		})
		if err != nil {
			t.Fatal(err)
		}
		if !got.ReadOnly || got.Posted || got.Approved {
			t.Fatalf("result %+v", got)
		}
		if spy.posts != 0 || spy.approves != 0 {
			t.Fatalf("mutator posts %d approves %d", spy.posts, spy.approves)
		}
		if !bytes.Equal(before, body) {
			t.Fatal("report bytes changed")
		}

		dir := t.TempDir()
		path := filepath.Join(dir, "report.json")
		if err := os.WriteFile(path, body, 0o644); err != nil {
			t.Fatal(err)
		}
		code, stdout, stderr := executeCI(t, path, currentHead)
		if code != 0 {
			t.Fatalf("command exit %d\nstderr:\n%s\nstdout:\n%s", code, stderr, stdout)
		}
		if !bytes.Equal(mustRead(t, path), body) {
			t.Fatal("command rewrote the report")
		}
		var decoded cli.SnapshotGate
		if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
			t.Fatalf("stdout %s: %v", stdout, err)
		}
		if !decoded.ReadOnly || decoded.Posted || decoded.Approved {
			t.Fatalf("command result %+v", decoded)
		}
	})

	t.Run("pipeline_example", func(t *testing.T) {
		example := cli.PipelineExample
		if !strings.Contains(example, "changegraph ci") || !strings.Contains(example, "--file") || !strings.Contains(example, "--head") {
			t.Fatalf("example does not show the read-only CI command:\n%s", example)
		}
		lower := strings.ToLower(example)
		for _, forbidden := range []string{
			"api_key", "api-key", "apikey", "secret", "password", "openrouter",
			"sk-", "bearer", "approve", "github_token", "token",
		} {
			if strings.Contains(lower, forbidden) {
				t.Fatalf("pipeline example contains %q", forbidden)
			}
		}
	})
}

func runGate(t *testing.T, report []byte, head string) cli.SnapshotGate {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "report.json")
	if err := os.WriteFile(path, report, 0o644); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := executeCI(t, path, head)
	var got cli.SnapshotGate
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("stdout %s\nstderr %s\n%v", stdout, stderr, err)
	}
	if got.Exit != code {
		t.Fatalf("stdout exit %d command exit %d stderr %s", got.Exit, code, stderr)
	}
	return got
}

func executeCI(t *testing.T, file, head string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	cmd := cli.NewCICommand(cli.Dependencies{})
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	cmd.SetArgs([]string{"--file", file, "--head", head})
	err := cmd.Execute()
	if err == nil {
		return 0, stdout.String(), stderr.String()
	}
	var gate *cli.Error
	if !errors.As(err, &gate) {
		t.Fatalf("error %v\nstdout %s\nstderr %s", err, stdout.String(), stderr.String())
	}
	return gate.Exit, stdout.String(), stderr.String()
}

func gateReport(t *testing.T, head string, gaps []string, waiver bool) []byte {
	t.Helper()
	if gaps == nil {
		gaps = []string{}
	}
	records := []map[string]string{}
	count := 0
	if waiver {
		count = 1
		records = append(records, map[string]string{
			"id":      "w-risk",
			"status":  "waived",
			"summary": "accepted residual risk",
		})
	}
	doc := map[string]any{
		"exportVersion": 1,
		"format":        "json",
		"policyVersion": "policy-2026.1",
		"snapshot": map[string]string{
			"repoId":  "acme/payments",
			"baseSha": "1111aaaa",
			"headSha": head,
		},
		"gaps": gaps,
		"waiver": map[string]any{
			"count":   count,
			"records": records,
		},
		"coverage": map[string]any{
			"snapshot": map[string]string{
				"repoId":  "acme/payments",
				"baseSha": "1111aaaa",
				"headSha": head,
			},
			"readinessOk": len(gaps) == 0,
		},
	}
	body, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

type recordingPublisher struct {
	posts    int
	approves int
}

func (r *recordingPublisher) Post(context.Context, string) error {
	r.posts++
	return nil
}

func (r *recordingPublisher) Approve(context.Context, string) error {
	r.approves++
	return nil
}
