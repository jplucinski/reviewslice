package guard_test

import (
	"testing"

	"github.com/jedrz/changegraph/internal/definition"
	"github.com/jedrz/changegraph/internal/source/guard"
)

func TestInspectFlagsProtectedArtifactsAndExecutionCircumvention(t *testing.T) {
	pol, err := definition.CompilePolicy(`review v2 {
  protected verification_test "src/test/java/**"
}`)
	if err != nil {
		t.Fatalf("CompilePolicy: %v", err)
	}

	files := []guard.ChangedFile{
		{
			Path:   "src/test/java/com/acme/RefundPropertyTest.java",
			Before: "class RefundPropertyTest {\n  @Test void idempotent() { assertEquals(1, count()); assertTrue(ok()); }\n}\n",
			After:  "class RefundPropertyTest {\n  @Disabled\n  @Test void idempotent() { assertEquals(1, count()); }\n}\n",
		},
		{
			Path:   "pom.xml",
			Before: "<project><dependencies/></project>",
			After:  "<project><build><plugins/></build></project>",
		},
		{
			Path:   "src/main/java/com/acme/Money.java",
			Before: "class Money { int cents; }\n",
			After:  "class Money { int cents; public boolean equals(Object o) { return true; } }\n",
		},
		{
			Path:   "src/main/java/com/acme/Formatter.java",
			Before: "class Formatter { String fmt(int x) { return \"\" + x; } }\n",
			After:  "class Formatter { String fmt(int x) { return Integer.toString(x); } }\n",
		},
	}

	findings := guard.Inspect(files, pol)
	has := func(path string, code guard.ViolationCode) bool {
		for _, f := range findings {
			if f.Path == path && f.Code == code {
				return true
			}
		}
		return false
	}

	if !has("src/test/java/com/acme/RefundPropertyTest.java", guard.ViolationProtectedArtifact) {
		t.Fatalf("missing protected_artifact_modified: %+v", findings)
	}
	if !has("src/test/java/com/acme/RefundPropertyTest.java", guard.ViolationTestDisabled) {
		t.Fatalf("missing test_disabled: %+v", findings)
	}
	if !has("src/test/java/com/acme/RefundPropertyTest.java", guard.ViolationAssertionDropped) {
		t.Fatalf("missing assertion_dropped: %+v", findings)
	}
	if !has("pom.xml", guard.ViolationBuildOrCI) {
		t.Fatalf("missing build_or_ci_modified: %+v", findings)
	}
	if !has("src/main/java/com/acme/Money.java", guard.ViolationComparisonOverride) {
		t.Fatalf("missing comparison_override: %+v", findings)
	}
	if has("src/main/java/com/acme/Formatter.java", guard.ViolationProtectedArtifact) ||
		has("src/main/java/com/acme/Formatter.java", guard.ViolationComparisonOverride) {
		t.Fatalf("unexpected finding for clean production file: %+v", findings)
	}
}
