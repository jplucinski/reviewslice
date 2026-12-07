package guard

import (
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"

	"github.com/jedrz/changegraph/internal/definition"
)

// ViolationCode identifies one deterministic protected-artifact or execution-independence trigger.
type ViolationCode string

const (
	ViolationProtectedArtifact  ViolationCode = "protected_artifact_modified"
	ViolationBuildOrCI          ViolationCode = "build_or_ci_modified"
	ViolationTestDisabled       ViolationCode = "test_disabled"
	ViolationAssertionDropped   ViolationCode = "assertion_dropped"
	ViolationComparisonOverride ViolationCode = "comparison_override"
)

// ChangedFile is the before/after content of one changed repository path.
type ChangedFile struct {
	Path   string
	Before string
	After  string
}

// Finding is one deterministic guard finding that escalates a change to manual review.
type Finding struct {
	Path     string
	Code     ViolationCode
	Category definition.ProtectedCategory
	Detail   string
}

var (
	disablePattern    = regexp.MustCompile(`@(Disabled|Ignore)\b|\bAssumptions\.assume`)
	assertionPattern  = regexp.MustCompile(`\b(assertEquals|assertNotEquals|assertTrue|assertFalse|assertNull|assertNotNull|assertThrows|assertDoesNotThrow|assertThat|verify)\s*\(`)
	comparisonPattern = regexp.MustCompile(`\b(equals|hashCode|compareTo)\s*\(`)
)

// Inspect evaluates changed files deterministically against policy and execution-independence rules.
func Inspect(files []ChangedFile, policy definition.ReviewPolicy) []Finding {
	sorted := append([]ChangedFile(nil), files...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Path < sorted[j].Path })

	var findings []Finding
	for _, f := range sorted {
		clean := strings.TrimPrefix(path.Clean(strings.ReplaceAll(f.Path, "\\", "/")), "./")
		if rule, ok := policy.MatchProtected(clean); ok {
			findings = append(findings, Finding{
				Path:     clean,
				Code:     ViolationProtectedArtifact,
				Category: rule.Category,
				Detail:   fmt.Sprintf("matches protected %s rule %q", rule.Category, rule.Pattern),
			})
		}
		if isBuildOrCIPath(clean) {
			findings = append(findings, Finding{
				Path:     clean,
				Code:     ViolationBuildOrCI,
				Category: definition.ProtectedBuildCI,
				Detail:   "modifies build, dependency, or CI execution configuration",
			})
		}
		if isJavaTestPath(clean) {
			beforeDis := len(disablePattern.FindAllString(f.Before, -1))
			afterDis := len(disablePattern.FindAllString(f.After, -1))
			if afterDis > beforeDis {
				findings = append(findings, Finding{
					Path:     clean,
					Code:     ViolationTestDisabled,
					Category: definition.ProtectedVerificationTest,
					Detail:   fmt.Sprintf("disabled-test markers increased from %d to %d", beforeDis, afterDis),
				})
			}
			beforeAssert := len(assertionPattern.FindAllString(f.Before, -1))
			afterAssert := len(assertionPattern.FindAllString(f.After, -1))
			if afterAssert < beforeAssert {
				findings = append(findings, Finding{
					Path:     clean,
					Code:     ViolationAssertionDropped,
					Category: definition.ProtectedVerificationTest,
					Detail:   fmt.Sprintf("assertion calls decreased from %d to %d", beforeAssert, afterAssert),
				})
			}
		} else if strings.HasSuffix(clean, ".java") {
			beforeCmp := comparisonLines(f.Before)
			afterCmp := comparisonLines(f.After)
			if afterCmp != "" && afterCmp != beforeCmp {
				findings = append(findings, Finding{
					Path:     clean,
					Code:     ViolationComparisonOverride,
					Category: definition.ProtectedVerificationTest,
					Detail:   "added or modified equals/hashCode/compareTo in production code",
				})
			}
		}
	}
	return findings
}

func isBuildOrCIPath(clean string) bool {
	base := path.Base(clean)
	switch base {
	case "pom.xml", "build.gradle", "build.gradle.kts", "settings.gradle", "settings.gradle.kts", "Makefile", "junit-platform.properties":
		return true
	}
	return strings.HasPrefix(clean, ".github/workflows/") || strings.HasPrefix(clean, ".gitlab-ci")
}

func isJavaTestPath(clean string) bool {
	if !strings.HasSuffix(clean, ".java") {
		return false
	}
	if strings.HasPrefix(clean, "src/test/") || strings.Contains(clean, "/src/test/") {
		return true
	}
	base := path.Base(clean)
	return strings.HasSuffix(base, "Test.java") || strings.HasSuffix(base, "Tests.java") || strings.HasSuffix(base, "IT.java")
}

func comparisonLines(src string) string {
	var matched []string
	for _, line := range strings.Split(src, "\n") {
		if comparisonPattern.MatchString(line) {
			matched = append(matched, strings.TrimSpace(line))
		}
	}
	return strings.Join(matched, "\n")
}
