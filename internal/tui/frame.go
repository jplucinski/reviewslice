package tui

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

type hunkRow struct {
	Num, Sign, Text string
	Src             int
	Side            string
	Added, Removed  bool
}

const browseFooter = "up/down line · space next · v view · r decision · q quit"

func hunkRows(diff, mode string) []hunkRow {
	if diff == "" || diff == "no diff" {
		return nil
	}
	lines := strings.Split(diff, "\n")
	i := 0
	oldStart, newStart := 1, 1
	if len(lines) > 0 && strings.HasPrefix(lines[0], "@@") {
		oldStart, newStart = parseHunkHeader(lines[0])
		i = 1
	}
	oldLine, newLine := oldStart, newStart
	var out []hunkRow
	for ; i < len(lines); i++ {
		line := lines[i]
		if line == "" {
			continue
		}
		var row hunkRow
		switch mode {
		case "DIFF":
			switch line[0] {
			case ' ':
				row = hunkRow{Num: strconv.Itoa(newLine), Sign: " ", Text: strings.TrimPrefix(line, " "), Src: newLine, Side: "new"}
				oldLine++
				newLine++
			case '-':
				row = hunkRow{Sign: "-", Text: strings.TrimPrefix(line, "-"), Removed: true, Src: oldLine, Side: "old"}
				oldLine++
			case '+':
				row = hunkRow{Num: strconv.Itoa(newLine), Sign: "+", Text: strings.TrimPrefix(line, "+"), Added: true, Src: newLine, Side: "new"}
				newLine++
			default:
				row = hunkRow{Text: line, Src: oldLine, Side: "old"}
			}
			out = append(out, row)
		case "BASE":
			switch line[0] {
			case ' ':
				row = hunkRow{Num: strconv.Itoa(oldLine), Text: strings.TrimPrefix(line, " "), Src: oldLine, Side: "old"}
				oldLine++
				newLine++
				out = append(out, row)
			case '-':
				row = hunkRow{Num: strconv.Itoa(oldLine), Text: strings.TrimPrefix(line, "-"), Src: oldLine, Side: "old"}
				oldLine++
				out = append(out, row)
			case '+':
				newLine++
			}
		case "HEAD":
			switch line[0] {
			case ' ':
				row = hunkRow{Num: strconv.Itoa(newLine), Text: strings.TrimPrefix(line, " "), Src: newLine, Side: "new"}
				oldLine++
				newLine++
				out = append(out, row)
			case '+':
				row = hunkRow{Num: strconv.Itoa(newLine), Text: strings.TrimPrefix(line, "+"), Src: newLine, Side: "new"}
				newLine++
				out = append(out, row)
			case '-':
				oldLine++
			}
		}
	}
	if out == nil {
		return []hunkRow{}
	}
	return out
}

func pageFrame(kind, title, paragraph string, facts [][2]string, extra, footer string, index, n, width, height int) string {
	scroll := pageScrollContent(paragraph, title, facts, extra, width)
	return paintPageFrame(kind, title, scroll, 0, footer, index, n, width, height)
}

func pageScrollContent(paragraph, title string, facts [][2]string, extra string, width int) []string {
	var scroll []string
	if paragraph != "" && paragraph != title {
		scroll = append(scroll, flattenWrap(strings.Split(paragraph, "\n"), width)...)
	}
	for _, f := range facts {
		scroll = append(scroll, flattenWrap([]string{f[0] + "  " + f[1]}, width)...)
	}
	if extra != "" {
		scroll = append(scroll, flattenWrap(strings.Split(extra, "\n"), width)...)
	}
	return scroll
}

func paintPageFrame(kind, title string, scroll []string, offset int, footer string, index, n, width, height int) string {
	if width < 1 {
		width = 1
	}
	if height < 1 {
		height = 1
	}
	lines := make([]string, height)
	put := func(i int, s string) {
		if i >= 0 && i < height {
			lines[i] = s
		}
	}
	put(0, topLine(kind, index, n, width))
	if height == 1 {
		return strings.Join(lines, "\n")
	}
	put(height-1, wrapFooter(footer, width))
	bodyRows := height - 2
	if bodyRows < 1 {
		return strings.Join(lines, "\n")
	}
	var body []string
	body = append(body, "")
	body = append(body, titleDisplayLines(title, width)...)
	if offset < 0 {
		offset = 0
	}
	if offset > len(scroll) {
		offset = len(scroll)
	}
	rest := scroll[offset:]
	for i := 0; len(body) < bodyRows && i < len(rest); i++ {
		body = append(body, rest[i])
	}
	for len(body) < bodyRows {
		body = append(body, "")
	}
	for i := 0; i < bodyRows && i+1 < height-1; i++ {
		put(i+1, body[i])
	}
	return strings.Join(lines, "\n")
}

func hunkFrame(path string, index, n, hunk int, agent, mode, footer string, rows []hunkRow, offset, width, height int) string {
	if width < 1 {
		width = 1
	}
	if height < 1 {
		height = 1
	}
	lines := make([]string, height)
	put := func(i int, s string) {
		if i >= 0 && i < height {
			lines[i] = s
		}
	}
	put(0, topLine(path, index, n, width))
	if height == 1 {
		return strings.Join(lines, "\n")
	}
	footerRow := height - 1
	put(footerRow, wrapFooter(mode+" · "+footer, width))
	if height == 2 {
		return strings.Join(lines, "\n")
	}
	put(1, wrapFooter(fmt.Sprintf("hunk %d · %s", hunk, agent), width))
	codeEnd := footerRow - 1
	if codeEnd < 2 {
		return strings.Join(lines, "\n")
	}
	display, _ := hunkDisplayLines(rows, mode, width)
	start := offset
	if start < 0 {
		start = 0
	}
	if start > len(display) {
		start = len(display)
	}
	codeRows := codeEnd - 2 + 1
	end := start + codeRows
	if end > len(display) {
		end = len(display)
	}
	slot := 2
	if rows == nil {
		if slot <= codeEnd {
			nd := wrapPlain("no diff", width)
			put(slot, nd[0])
		}
	} else {
		for _, line := range display[start:end] {
			if slot > codeEnd {
				break
			}
			put(slot, line)
			slot++
		}
	}
	return strings.Join(lines, "\n")
}

func hunkDisplayLines(rows []hunkRow, mode string, width int) (display []string, rowAt []int) {
	addStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
	delStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
	for i, row := range rows {
		for _, line := range renderHunkRowWrapped(row, mode, width, addStyle, delStyle) {
			display = append(display, line)
			rowAt = append(rowAt, i)
		}
	}
	return display, rowAt
}

func renderHunkRowWrapped(row hunkRow, mode string, width int, addStyle, delStyle lipgloss.Style) []string {
	if mode != "DIFF" {
		prefix := row.Num
		if prefix != "" {
			prefix += " "
		}
		return wrapCells(prefix+row.Text, width)
	}
	gutter := fmt.Sprintf("%-3s %s ", row.Num, row.Sign)
	gutterW := lipgloss.Width(gutter)
	if width <= gutterW {
		line := clipCells(gutter, width)
		if row.Added {
			line = addStyle.Render(line)
		} else if row.Removed {
			line = delStyle.Render(line)
		}
		return []string{line}
	}
	textW := width - gutterW
	if textW < 1 {
		textW = 1
	}
	parts := wrapCells(row.Text, textW)
	out := make([]string, 0, len(parts))
	for i, part := range parts {
		line := gutter + part
		if i > 0 {
			line = strings.Repeat(" ", gutterW) + part
		}
		if row.Added {
			line = addStyle.Render(line)
		} else if row.Removed {
			line = delStyle.Render(line)
		}
		out = append(out, line)
	}
	if len(out) == 0 {
		line := gutter
		if row.Added {
			line = addStyle.Render(line)
		} else if row.Removed {
			line = delStyle.Render(line)
		}
		out = append(out, line)
	}
	return out
}

func topLine(left string, index, n, width int) string {
	right := ""
	if n > 0 {
		right = fmt.Sprintf("%d/%d", index, n)
	}
	if right == "" {
		return wrapFooter(left, width)
	}
	rightW := runeLen(right)
	if width <= rightW {
		return wrapFooter(right, width)
	}
	maxLeft := width - rightW - 1
	if maxLeft < 0 {
		maxLeft = 0
	}
	lr := []rune(left)
	if len(lr) > maxLeft {
		lr = lr[:maxLeft]
	}
	left = string(lr)
	gap := width - runeLen(left) - rightW
	if gap < 1 {
		gap = 1
	}
	return left + strings.Repeat(" ", gap) + right
}

func titleDisplayLines(title string, width int) []string {
	parts := strings.Split(title, "\n")
	if len(parts) > 2 {
		parts = parts[:2]
	}
	var out []string
	for _, p := range parts {
		for _, w := range wrapPlain(p, width) {
			out = append(out, w)
			if len(out) >= 2 {
				return out
			}
		}
	}
	if len(out) == 0 {
		out = append(out, "")
	}
	return out
}

func wrapMultiline(text string, width int) []string {
	return flattenWrap(strings.Split(text, "\n"), width)
}

func flattenWrap(lines []string, width int) []string {
	var out []string
	for _, line := range lines {
		out = append(out, wrapPlain(line, width)...)
	}
	return out
}

const hunkTabWidth = 4

func normalizeHunkText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.ReplaceAll(s, "\t", strings.Repeat(" ", hunkTabWidth))
	return strings.Map(func(r rune) rune {
		if r == '\n' {
			return -1
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

func clipCells(s string, width int) string {
	if width < 1 {
		width = 1
	}
	if lipgloss.Width(s) <= width {
		return s
	}
	return ansi.Truncate(s, width, "")
}

func wrapCells(s string, width int) []string {
	if width < 1 {
		width = 1
	}
	s = normalizeHunkText(s)
	if s == "" {
		return []string{""}
	}
	var lines []string
	rest := s
	for len(rest) > 0 {
		var line strings.Builder
		lineW := 0
		for len(rest) > 0 {
			cluster, cw := ansi.FirstGraphemeCluster(rest, ansi.GraphemeWidth)
			if lineW == 0 && cw > width {
				line.WriteString(cluster)
				rest = rest[len(cluster):]
				break
			}
			if lineW+cw > width {
				break
			}
			line.WriteString(cluster)
			lineW += cw
			rest = rest[len(cluster):]
		}
		if line.Len() == 0 {
			cluster, _ := ansi.FirstGraphemeCluster(rest, ansi.GraphemeWidth)
			line.WriteString(cluster)
			rest = rest[len(cluster):]
		}
		lines = append(lines, line.String())
	}
	return lines
}

func wrapPlain(s string, width int) []string {
	if width < 1 {
		width = 1
	}
	r := []rune(s)
	if len(r) == 0 {
		return []string{""}
	}
	var out []string
	for len(r) > 0 {
		n := width
		if n > len(r) {
			n = len(r)
		}
		out = append(out, string(r[:n]))
		r = r[n:]
	}
	return out
}

func wrapFooter(s string, width int) string {
	parts := wrapPlain(s, width)
	if len(parts) == 0 {
		return ""
	}
	return parts[0]
}

func runeLen(s string) int { return len([]rune(stripANSI(s))) }

func parseHunkHeader(hdr string) (oldStart, newStart int) {
	oldStart, newStart = 1, 1
	parts := strings.Fields(hdr)
	for _, p := range parts {
		if strings.HasPrefix(p, "-") {
			rest := strings.TrimPrefix(p, "-")
			rest = strings.TrimSuffix(rest, ",")
			if i := strings.Index(rest, ","); i >= 0 {
				rest = rest[:i]
			}
			oldStart, _ = strconv.Atoi(rest)
		}
		if strings.HasPrefix(p, "+") {
			rest := strings.TrimPrefix(p, "+")
			rest = strings.TrimSuffix(rest, ",")
			if i := strings.Index(rest, ","); i >= 0 {
				rest = rest[:i]
			}
			newStart, _ = strconv.Atoi(rest)
		}
	}
	return oldStart, newStart
}
