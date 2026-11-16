package walk

import "strings"

// PromptDiff is the model-facing diff. The 81st line is omitted and truncated is true.
func PromptDiff(before, after string) (string, bool) {
	var lines []string
	if before != after {
		for _, line := range strings.Split(before, "\n") {
			lines = append(lines, "-"+line)
		}
		for _, line := range strings.Split(after, "\n") {
			lines = append(lines, "+"+line)
		}
	}
	truncated := len(lines) > 80
	if truncated {
		lines = lines[:80]
	}
	return strings.Join(lines, "\n"), truncated
}