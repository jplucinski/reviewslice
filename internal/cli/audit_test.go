package cli_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/jedrz/changegraph/internal/cli"
	"github.com/jedrz/changegraph/internal/engine"
)

func TestAuditRecordAndSummaryCommands(t *testing.T) {
	stateDir := t.TempDir()
	var buf bytes.Buffer
	root := cli.NewRoot(cli.Dependencies{Stdout: &buf})
	root.SetArgs([]string{
		"--state-dir", stateDir,
		"audit", "record",
		"--id", "aud-1",
		"--head", "sha-1",
		"--class", "refund_lib_swap",
		"--auditor", "human:jane",
		"--defect",
		"--cause", "wrong_spec",
		"--notes", "currency rounding unspecified",
	})
	if err := root.Execute(); err != nil {
		t.Fatalf("audit record: %v", err)
	}

	buf.Reset()
	root = cli.NewRoot(cli.Dependencies{Stdout: &buf})
	root.SetArgs([]string{"--state-dir", stateDir, "audit", "summary"})
	if err := root.Execute(); err != nil {
		t.Fatalf("audit summary: %v", err)
	}

	var summary engine.AuditSummary
	if err := json.Unmarshal(buf.Bytes(), &summary); err != nil {
		t.Fatalf("unmarshal summary: %v (%s)", err, buf.String())
	}
	if summary.TotalAudited != 1 || summary.DefectsFound != 1 || summary.ByCause[engine.CauseWrongSpec] != 1 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
}
