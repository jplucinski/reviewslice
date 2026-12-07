package presentation_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/jedrz/changegraph/internal/definition"
	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/presentation"
	"github.com/jedrz/changegraph/internal/review"
)

func TestBuildAndRenderProofBundleDeterministicJSON(t *testing.T) {
	snap := review.SnapshotRef{RepoID: "r1", BaseSHA: "base1", HeadSHA: "head1"}
	g := review.Graph{
		SchemaVersion: "1.0",
		GraphID:       "g1",
		Snapshot:      snap,
		Nodes: []review.Node{
			{ID: "inv-4", Type: review.NodeTypeInvariant, Title: "Idempotent"},
			{ID: "inv-1", Type: review.NodeTypeInvariant, Title: "Bounded"},
		},
	}
	triage := engine.TriageReport{
		Snapshot:      snap,
		PolicyVersion: "v3",
		Outcome:       engine.TriageAutoAcceptable,
		MatchedClass:  "refund_lib_swap",
		AuthorizedBy:  "owner:jane",
		Reversibility: definition.Irreversible,
	}
	ev := []review.Evidence{
		{
			ID:          "e2",
			Kind:        "test_run",
			Outcome:     review.OutcomePassed,
			ExecutionID: "run-9",
			CheckOrigin: review.OriginBase,
			Independence: &review.IndependenceFlags{
				AuthorityOK: true, ExecutionOK: true, ReasoningOK: true,
			},
		},
	}

	bundle := presentation.BuildProofBundle(g, triage, ev, nil)
	if bundle.AcceptanceMode != presentation.ModeAutoAccepted {
		t.Fatalf("expected auto_accepted, got %q", bundle.AcceptanceMode)
	}
	if len(bundle.InvariantIDs) != 2 || bundle.InvariantIDs[0] != "inv-1" {
		t.Fatalf("expected sorted invariant IDs, got %v", bundle.InvariantIDs)
	}

	var out1, out2 bytes.Buffer
	cov := engine.CoverageReport{Snapshot: snap, PolicyVersion: "v3"}
	opts := presentation.ReportOptions{Format: presentation.FormatJSON, OmitTimestamps: true, ProofBundle: &bundle}
	if err := presentation.RenderReport(&out1, g, cov, opts); err != nil {
		t.Fatalf("RenderReport 1: %v", err)
	}
	if err := presentation.RenderReport(&out2, g, cov, opts); err != nil {
		t.Fatalf("RenderReport 2: %v", err)
	}
	if out1.String() != out2.String() {
		t.Fatalf("expected deterministic output")
	}

	var decoded struct {
		ProofBundle *presentation.ProofBundle `json:"proofBundle"`
	}
	if err := json.Unmarshal(out1.Bytes(), &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if decoded.ProofBundle == nil || decoded.ProofBundle.MatchedClass != "refund_lib_swap" {
		t.Fatalf("unexpected decoded bundle: %+v", decoded.ProofBundle)
	}
}
