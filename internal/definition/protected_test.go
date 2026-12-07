package definition_test

import (
	"errors"
	"testing"

	"github.com/jedrz/changegraph/internal/definition"
)

func TestCompilePolicyProtectedArtifactsAndMatching(t *testing.T) {
	src := `review v2 {
  require human_review
  protected spec "docs/specs/**"
  protected verification_test "src/test/java/**"
  protected build_and_ci ".github/workflows/*"
  protected policy_definition ".changegraph/**"
}`
	pol, err := definition.CompilePolicy(src)
	if err != nil {
		t.Fatalf("CompilePolicy failed: %v", err)
	}
	if len(pol.Protected) != 4 {
		t.Fatalf("expected 4 protected rules, got %d", len(pol.Protected))
	}

	rule, ok := pol.MatchProtected("src/test/java/com/acme/RefundPropertyTest.java")
	if !ok || rule.Category != definition.ProtectedVerificationTest {
		t.Fatalf("expected verification_test match, got ok=%v rule=%+v", ok, rule)
	}

	rule, ok = pol.MatchProtected(".github/workflows/ci.yml")
	if !ok || rule.Category != definition.ProtectedBuildCI {
		t.Fatalf("expected build_and_ci match, got ok=%v rule=%+v", ok, rule)
	}

	if _, ok := pol.MatchProtected("src/main/java/com/acme/RefundService.java"); ok {
		t.Fatalf("unexpected protected match for production source file")
	}
}

func TestCompilePolicyRejectsUnknownProtectedCategory(t *testing.T) {
	src := `review v2 {
  protected mystery "src/**"
}`
	_, err := definition.CompilePolicy(src)
	if !errors.Is(err, definition.ErrInvalidPolicy) {
		t.Fatalf("expected ErrInvalidPolicy, got %v", err)
	}
}

func TestCompilePolicyRejectsEmptyProtectedPattern(t *testing.T) {
	src := `review v2 {
  protected spec ""
}`
	_, err := definition.CompilePolicy(src)
	if !errors.Is(err, definition.ErrInvalidPolicy) {
		t.Fatalf("expected ErrInvalidPolicy, got %v", err)
	}
}
