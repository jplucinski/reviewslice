package tui

import (
	"fmt"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
)

type hunkRow struct {
	Num, Sign, Text string
	Src             int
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
				row = hunkRow{Num: strconv.Itoa(newLine), Sign: " ", Text: strings.TrimPrefix(line, " "), Src: newLine}
				oldLine++
				newLine++
			case '-':
				row = hunkRow{Sign: "-", Text: strings.TrimPrefix(line, "-"), Removed: true, Src: oldLine}
				oldLine++
			case '+':
				row = hunkRow{Num: strconv.Itoa(newLine), Sign: "+", Text: strings.TrimPrefix(line, "+"), Added: true, Src: newLine}
				newLine++
			default:
				row = hunkRow{Text: line, Src: oldLine}
			}
			if row.Text != "" {
				out = append(out, row)
			}
		case "BASE":
			switch line[0] {
			case ' ':
				row = hunkRow{Num: strconv.Itoa(oldLine), Text: strings.TrimPrefix(line, " "), Src: oldLine}
				oldLine++
				newLine++
				out = append(out, row)
			case '-':
				row = hunkRow{Num: strconv.Itoa(oldLine), Text: strings.TrimPrefix(line, "-"), Src: oldLine}
				oldLine++
				out = append(out, row)
			case '+':
				newLine++
			}
		case "HEAD":
			switch line[0] {
			case ' ':
				row = hunkRow{Num: strconv.Itoa(newLine), Text: strings.TrimPrefix(line, " "), Src: newLine}
				oldLine++
				newLine++
				out = append(out, row)
			case '+':
				row = hunkRow{Num: strconv.Itoa(newLine), Text: strings.TrimPrefix(line, "+"), Src: newLine}
				newLine++
				out = append(out, row)
			case '-':
				oldLine++
			}
		}
	}
	return out
}

func pageFrame(kind, title, paragraph string, facts [][2]string, extra, footer string, index, n, width, height int) string {
	var scroll []string
	if paragraph != "" && paragraph != title {
		scroll = append(scroll, clipLines(paragraph, -1, width)...)
	}
	for _, f := range facts {
		scroll = append(scroll, clipLine(f[0]+"  "+f[1], width))
	}
	if extra != "" {
		scroll = append(scroll, clipLines(extra, -1, width)...)
	}
	return pageFrameScroll(kind, title, scroll, 0, footer, index, n, width, height)
}

func pageFrameScroll(kind, title string, scroll []string, offset int, footer string, index, n, width, height int) string {
	if width < 1 {
		width = 1
	}
	if height < 1 {
		height = 1
	}
	bodySlots := height - 2
	if bodySlots < 1 {
		bodySlots = 1
	}
	var body []string
	body = append(body, "")
	body = append(body, clipLines(title, 2, width)...)
	if offset < 0 {
		offset = 0
	}
	if offset > len(scroll) {
		offset = len(scroll)
	}
	rest := scroll[offset:]
	for i := 0; len(body) < bodySlots && i < len(rest); i++ {
		body = append(body, rest[i])
	}
	for len(body) < bodySlots {
		body = append(body, "")
	}
	top := topLine(kind, index, n, width)
	lines := make([]string, height)
	lines[0] = top
	for i := 0; i < bodySlots; i++ {
		lines[i+1] = body[i]
	}
	if height > 1 {
		lines[height-1] = clipLine(footer, width)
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
	codeRows := height - 3
	if codeRows < 1 {
		codeRows = 1
	}
	addStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
	delStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
	lines := make([]string, height)
	lines[0] = topLine(path, index, n, width)
	lines[1] = clipLine(fmt.Sprintf("hunk %d · %s", hunk, agent), width)
	start := offset
	if start < 0 {
		start = 0
	}
	if start > len(rows) {
		start = len(rows)
	}
	end := start + codeRows
	if end > len(rows) {
		end = len(rows)
	}
	slot := 2
	if rows == nil {
		lines[slot] = clipLine("no diff", width)
		slot++
	} else {
		for _, row := range rows[start:end] {
			line := renderHunkRow(row, mode, width, addStyle, delStyle)
			lines[slot] = line
			slot++
		}
	}
	for slot < height-1 {
		lines[slot] = ""
		slot++
	}
	if height > 1 {
		lines[height-1] = clipLine(mode+" · "+footer, width)
	}
	return strings.Join(lines, "\n")
}

func renderHunkRow(row hunkRow, mode string, width int, addStyle, delStyle lipgloss.Style) string {
	if mode != "DIFF" {
		line := row.Num
		if line != "" {
			line += " "
		}
		line += row.Text
		return clipLine(line, width)
	}
	gutter := fmt.Sprintf("%-3s %s ", row.Num, row.Sign)
	text := row.Text
	plain := clipLine(gutter+text, width)
	if row.Added {
		return clipStyled(addStyle.Render(plain), width)
	}
	if row.Removed {
		return clipStyled(delStyle.Render(plain), width)
	}
	return plain
}

func topLine(left string, index, n, width int) string {
	right := ""
	if n > 0 {
		right = fmt.Sprintf("%d/%d", index, n)
	}
	if right == "" {
		return clipLine(left, width)
	}
	gap := width - runeLen(left) - runeLen(right)
	if gap < 1 {
		gap = 1
	}
	return clipLine(left+strings.Repeat(" ", gap)+right, width)
}

func clipLine(s string, width int) string {
	r := []rune(s)
	if len(r) <= width {
		return s
	}
	return string(r[:width])
}

func clipLines(s string, maxLines, width int) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		out = append(out, clipLine(line, width))
		if maxLines > 0 && len(out) >= maxLines {
			break
		}
	}
	return out
}

func clipStyled(s string, width int) string {
	r := []rune(s)
	if len(r) <= width {
		return s
	}
	return string(r[:width])
}

func runeLen(s string) int { return len([]rune(s)) }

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