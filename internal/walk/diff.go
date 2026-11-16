package walk

import (
	"fmt"
	"strings"
)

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

type editKind int

const (
	editEq editKind = iota
	editDel
	editIns
)

type edit struct {
	kind     editKind
	text     string
	old, new int
}

// Unified returns a context diff. The deck splits it on lines that start with @@.
func Unified(before, after string) string {
	if before == after {
		return ""
	}
	a := strings.Split(before, "\n")
	b := strings.Split(after, "\n")
	script := editScript(a, b)
	return formatHunks(script, 3)
}

func editScript(a, b []string) []edit {
	n, m := len(a), len(b)
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}
	var out []edit
	i, j := 0, 0
	oldN, newN := 1, 1
	for i < n && j < m {
		switch {
		case a[i] == b[j]:
			out = append(out, edit{editEq, a[i], oldN, newN})
			i, j, oldN, newN = i+1, j+1, oldN+1, newN+1
		case dp[i+1][j] >= dp[i][j+1]:
			out = append(out, edit{editDel, a[i], oldN, newN})
			i, oldN = i+1, oldN+1
		default:
			out = append(out, edit{editIns, b[j], oldN, newN})
			j, newN = j+1, newN+1
		}
	}
	for ; i < n; i, oldN = i+1, oldN+1 {
		out = append(out, edit{editDel, a[i], oldN, newN})
	}
	for ; j < m; j, newN = j+1, newN+1 {
		out = append(out, edit{editIns, b[j], oldN, newN})
	}
	return out
}

func formatHunks(script []edit, context int) string {
	var b strings.Builder
	for _, hunk := range groupHunks(script, context) {
		oldStart, newStart := hunk[0].old, hunk[0].new
		oldCount, newCount := 0, 0
		for _, e := range hunk {
			if e.kind != editIns {
				oldCount++
			}
			if e.kind != editDel {
				newCount++
			}
		}
		fmt.Fprintf(&b, "@@ -%d,%d +%d,%d @@\n", oldStart, oldCount, newStart, newCount)
		for _, e := range hunk {
			switch e.kind {
			case editEq:
				b.WriteString(" " + e.text + "\n")
			case editDel:
				b.WriteString("-" + e.text + "\n")
			case editIns:
				b.WriteString("+" + e.text + "\n")
			}
		}
	}
	return b.String()
}

func groupHunks(script []edit, context int) [][]edit {
	var changed []int
	for i, e := range script {
		if e.kind != editEq {
			changed = append(changed, i)
		}
	}
	if len(changed) == 0 {
		return nil
	}
	var groups [][]edit
	start := changed[0]
	end := changed[0]
	for _, idx := range changed[1:] {
		if idx-end > context*2 {
			groups = append(groups, sliceContext(script, start, end, context))
			start = idx
		}
		end = idx
	}
	groups = append(groups, sliceContext(script, start, end, context))
	return groups
}

func sliceContext(script []edit, start, end, context int) []edit {
	from := start - context
	if from < 0 {
		from = 0
	}
	to := end + context
	if to >= len(script) {
		to = len(script) - 1
	}
	return append([]edit(nil), script[from:to+1]...)
}