package engine_test

import (
	"testing"

	"github.com/jedrz/changegraph/internal/definition"
	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source/guard"
)

func TestTriageChangeAutoAcceptsMatchingAuthorizedClassWithPassedEvidence(t *testing.T) {
	pol, err := definition.CompilePolicy(`review v3 {
  class refund_lib_swap {
    allow "src/main/java/com/acme/refund/**"
    forbid architecture
    reversibility irreversible
    require property_check
    require test_run
    authorizedBy "owner:jane"
  }
}`)
	if err != nil {
		t.Fatalf("CompilePolicy: %v", err)
	}
	snap := review.SnapshotRef{RepoID: "r1", BaseSHA: "a", HeadSHA: "b"}
	g := review.Graph{
		Snapshot: snap,
		Assessments: []review.Assessment{
			{Dimension: review.DimBehavior, Status: review.ImpactAffected},
			{Dimension: review.DimArchitecture, Status: review.ImpactUnaffected},
		},
	}
	ev := []review.Evidence{
		{ID: "e1", Kind: "property_check", Outcome: review.OutcomePassed, ExecutionID: "run-1"},
		{ID: "e2", Kind: "test_run", Outcome: review.OutcomePassed, ExecutionID: "run-1"},
	}

	report := engine.TriageChange(engine.TriageInput{
		Snapshot:     snap,
		Policy:       pol,
		ChangedPaths: []string{"src/main/java/com/acme/refund/Totals.java"},
		Graph:        g,
		Evidence:     ev,
	})
	if report.Outcome != engine.TriageAutoAcceptable {
		t.Fatalf("expected auto_acceptable, got %+v", report)
	}
	if report.MatchedClass != "refund_lib_swap" || report.AuthorizedBy != "owner:jane" {
		t.Fatalf("unexpected match metadata: %+v", report)
	}
}

func TestTriageChangeEscalatesOnGuardFindingOutsideClassOrMissingCheck(t *testing.T) {
	pol, err := definition.CompilePolicy(`review v3 {
  class refund_lib_swap {
    allow "src/main/java/com/acme/refund/**"
    forbid architecture
    reversibility reversible
    require property_check
    authorizedBy "owner:jane"
  }
}`)
	if err != nil {
		t.Fatalf("CompilePolicy: %v", err)
	}
	snap := review.SnapshotRef{RepoID: "r1", BaseSHA: "a", HeadSHA: "b"}

	r1 := engine.TriageChange(engine.TriageInput{
		Snapshot:     snap,
		Policy:       pol,
		ChangedPaths: []string{"src/main/java/com/acme/refund/Totals.java"},
		GuardFindings: []guard.Finding{
			{Path: "src/test/java/RefundPropertyTest.java", Code: guard.ViolationTestDisabled, Detail: "disabled"},
		},
		Evidence: []review.Evidence{{ID: "e1", Kind: "property_check", Outcome: review.OutcomePassed}},
	})
	if r1.Outcome != engine.TriageManualRequired || len(r1.Escalations) == 0 {
		t.Fatalf("expected manual_review_required on guard finding, got %+v", r1)
	}

	r2 := engine.TriageChange(engine.TriageInput{
		Snapshot:     snap,
		Policy:       pol,
		ChangedPaths: []string{"src/main/java/com/acme/auth/Gate.java"},
	})
	if r2.Outcome != engine.TriageManualRequired || r2.Escalations[0].Code != "outside_authorized_class" {
		t.Fatalf("expected outside_authorized_class, got %+v", r2)
	}

	r3 := engine.TriageChange(engine.TriageInput{
		Snapshot:          snap,
		Policy:            pol,
		ChangedPaths:      []string{"src/main/java/com/acme/refund/V2__drop.sql"},
		IrreversiblePaths: []string{"src/main/java/com/acme/refund/V2__drop.sql"},
		Evidence:          []review.Evidence{{ID: "e1", Kind: "property_check", Outcome: review.OutcomePassed}},
	})
	if r3.Outcome != engine.TriageManualRequired {
		t.Fatalf("expected escalation for irreversible path in reversible class, got %+v", r3)
	}

	r4 := engine.TriageChange(engine.TriageInput{
		Snapshot:     snap,
		Policy:       pol,
		ChangedPaths: []string{"src/main/java/com/acme/refund/Totals.java"},
		Graph: review.Graph{
			Assessments: []review.Assessment{
				{Dimension: review.DimArchitecture, Status: review.ImpactUnknown},
			},
		},
		Evidence: []review.Evidence{{ID: "e1", Kind: "property_check", Outcome: review.OutcomePassed}},
	})
	if r4.Outcome != engine.TriageManualRequired {
		t.Fatalf("expected escalation when forbidden dimension is unknown, got %+v", r4)
	}
}
