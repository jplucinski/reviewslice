package definition_test

import (
	"errors"
	"testing"

	"github.com/jedrz/changegraph/internal/definition"
)

func TestCompilePolicyAuthorizedClasses(t *testing.T) {
	src := `review v3 {
  class library_swap {
    allow "pom.xml"
    allow "src/main/java/com/acme/refund/**"
    forbid architecture
    forbid data
    reversibility irreversible
    require property_check
    require test_run
    authorizedBy "owner:jane"
    authorizedAt "2026-12-07"
  }
}`
	pol, err := definition.CompilePolicy(src)
	if err != nil {
		t.Fatalf("CompilePolicy: %v", err)
	}
	if len(pol.Classes) != 1 {
		t.Fatalf("expected 1 class, got %d", len(pol.Classes))
	}
	cls := pol.Classes[0]
	if cls.Name != "library_swap" || cls.Reversibility != definition.Irreversible || cls.AuthorizedBy != "owner:jane" {
		t.Fatalf("unexpected class: %+v", cls)
	}
	if !cls.MatchesPaths([]string{"src/main/java/com/acme/refund/Totals.java"}) {
		t.Fatalf("expected path to match class")
	}
	if cls.MatchesPaths([]string{"src/main/java/com/acme/auth/Auth.java"}) {
		t.Fatalf("unexpected match outside allowed paths")
	}
}

func TestCompilePolicyRejectsClassWithoutAuthorizer(t *testing.T) {
	src := `review v3 {
  class deps {
    allow "pom.xml"
    reversibility reversible
    require test_run
  }
}`
	_, err := definition.CompilePolicy(src)
	if !errors.Is(err, definition.ErrClassAuthorizerRequired) {
		t.Fatalf("expected ErrClassAuthorizerRequired, got %v", err)
	}
}

func TestCompilePolicyRejectsIrreversibleClassWithOnlyRolloutMonitor(t *testing.T) {
	src := `review v3 {
  class payments {
    allow "src/main/java/com/acme/pay/**"
    reversibility irreversible
    require staged_rollout_monitor
    authorizedBy "owner:jane"
  }
}`
	_, err := definition.CompilePolicy(src)
	if !errors.Is(err, definition.ErrIrreversibleRolloutCheck) {
		t.Fatalf("expected ErrIrreversibleRolloutCheck, got %v", err)
	}
}
