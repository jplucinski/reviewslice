package cli_test

import (
	"testing"

	"github.com/jedrz/changegraph/internal/cli"
)

func TestParseGitLogNumstatProducesDigestAndBoundaryWarnings(t *testing.T) {
	raw := "" +
		"COMMIT:c1\npayments/RefundService.java\nledger/LedgerRepo.java\n" +
		"COMMIT:c2\npayments/RefundService.java\nledger/LedgerRepo.java\n" +
		"COMMIT:c3\npayments/RefundService.java\nledger/LedgerRepo.java\n"

	d := cli.ParseGitLogNumstat("base-sha", "head-sha", raw)
	if d.CommitCount != 3 {
		t.Fatalf("expected 3 commits, got %d", d.CommitCount)
	}
	if len(d.CrossBoundaryWarnings) != 1 {
		t.Fatalf("expected 1 cross-boundary warning, got %v", d.CrossBoundaryWarnings)
	}
}
