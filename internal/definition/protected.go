package definition

import (
	"path"
	"strings"
)

func parseProtected(lx *policyLexer) (ProtectedArtifactRule, error) {
	if lx.next() != "protected" {
		return ProtectedArtifactRule{}, ErrInvalidPolicy
	}
	cat, ok := parseProtectedCategory(lx.next())
	if !ok || lx.kind() != pkString {
		return ProtectedArtifactRule{}, ErrInvalidPolicy
	}
	pattern := strings.TrimSpace(lx.next())
	if pattern == "" {
		return ProtectedArtifactRule{}, ErrInvalidPolicy
	}
	return ProtectedArtifactRule{Category: cat, Pattern: path.Clean(pattern)}, nil
}

func parseProtectedCategory(name string) (ProtectedCategory, bool) {
	switch ProtectedCategory(name) {
	case ProtectedSpec,
		ProtectedVerificationTest,
		ProtectedBuildCI,
		ProtectedTestDiscovery,
		ProtectedAgentPermissions,
		ProtectedPolicyDefinition,
		ProtectedDeployMonitor:
		return ProtectedCategory(name), true
	default:
		return "", false
	}
}

// MatchProtected returns the first protected rule matching filePath.
func (p ReviewPolicy) MatchProtected(filePath string) (ProtectedArtifactRule, bool) {
	clean := strings.TrimPrefix(path.Clean(strings.ReplaceAll(filePath, "\\", "/")), "./")
	for _, rule := range p.Protected {
		if matchGlob(rule.Pattern, clean) {
			return rule, true
		}
	}
	return ProtectedArtifactRule{}, false
}

func matchGlob(pattern, target string) bool {
	pattern = strings.TrimPrefix(path.Clean(strings.ReplaceAll(pattern, "\\", "/")), "./")
	if strings.HasSuffix(pattern, "/**") {
		prefix := strings.TrimSuffix(pattern, "/**")
		return target == prefix || strings.HasPrefix(target, prefix+"/")
	}
	if strings.Contains(pattern, "**") {
		parts := strings.SplitN(pattern, "**", 2)
		return strings.HasPrefix(target, parts[0]) && strings.HasSuffix(target, strings.TrimPrefix(parts[1], "/"))
	}
	ok, err := path.Match(pattern, target)
	return err == nil && ok
}
