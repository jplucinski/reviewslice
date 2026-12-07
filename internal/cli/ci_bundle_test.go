package cli_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/jedrz/changegraph/internal/cli"
	"github.com/jedrz/changegraph/internal/presentation"
)

func TestValidateSnapshotChecksProofBundleIntegrity(t *testing.T) {
	makeReport := func(b presentation.ProofBundle) []byte {
		raw, err := json.Marshal(map[string]any{
			"policyVersion": "v3",
			"snapshot":      map[string]any{"headSha": "head-1"},
			"gaps":          []string{},
			"proofBundle":   b,
		})
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		return raw
	}

	okGate, err := cli.ValidateSnapshot(context.Background(), cli.SnapshotGateInput{
		HeadSHA: "head-1",
		Report: makeReport(presentation.ProofBundle{
			HeadSHA:        "head-1",
			PolicyVersion:  "v3",
			AcceptanceMode: presentation.ModeAutoAccepted,
			MatchedClass:   "refund_lib_swap",
			AuthorizedBy:   "owner:jane",
			Evidence: []presentation.BundleEvidence{
				{ID: "e1", Kind: "property_check", Outcome: "PASSED", AuthorityOK: true, ExecutionOK: true, ReasoningOK: true},
			},
		}),
	})
	if err != nil || okGate.Exit != cli.ExitOK {
		t.Fatalf("expected OK for valid bundle, got gate=%+v err=%v", okGate, err)
	}

	badGate, err := cli.ValidateSnapshot(context.Background(), cli.SnapshotGateInput{
		HeadSHA: "head-1",
		Report: makeReport(presentation.ProofBundle{
			HeadSHA:        "head-1",
			PolicyVersion:  "v3",
			AcceptanceMode: presentation.ModeAutoAccepted,
			MatchedClass:   "refund_lib_swap",
			AuthorizedBy:   "owner:jane",
			Evidence: []presentation.BundleEvidence{
				{ID: "e1", Kind: "test_run", Outcome: "PASSED", AuthorityOK: false, ExecutionOK: true, ReasoningOK: true},
			},
		}),
	})
	if err != nil || badGate.Exit != cli.ExitBundleInvalid || badGate.Code != "BUNDLE_INVALID" {
		t.Fatalf("expected ExitBundleInvalid, got gate=%+v err=%v", badGate, err)
	}

	blockedGate, err := cli.ValidateSnapshot(context.Background(), cli.SnapshotGateInput{
		HeadSHA: "head-1",
		Report: makeReport(presentation.ProofBundle{
			HeadSHA:        "head-1",
			PolicyVersion:  "v3",
			AcceptanceMode: presentation.ModeBlocked,
			Escalations:    []string{"test_disabled:RefundPropertyTest.java"},
		}),
	})
	if err != nil || blockedGate.Exit != cli.ExitBundleInvalid || blockedGate.Code != "BUNDLE_BLOCKED" {
		t.Fatalf("expected BUNDLE_BLOCKED, got gate=%+v err=%v", blockedGate, err)
	}
}
