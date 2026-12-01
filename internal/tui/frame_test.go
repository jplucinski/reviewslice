package tui

import (
	"fmt"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestHunkRowsDiffBaseHead(t *testing.T) {
	diff := "@@ -40,2 +40,3 @@\n context\n-old\n+new\n"
	diffRows := hunkRows(diff, "DIFF")
	if len(diffRows) != 3 || diffRows[1].Sign != "-" || diffRows[1].Num != "" || !diffRows[1].Removed {
		t.Fatalf("diff %+v", diffRows)
	}
	if diffRows[2].Sign != "+" || diffRows[2].Num == "" || !diffRows[2].Added {
		t.Fatalf("add %+v", diffRows[2])
	}
	base := hunkRows(diff, "BASE")
	head := hunkRows(diff, "HEAD")
	if len(base) != 2 || base[1].Text != "old" || base[1].Sign != "" {
		t.Fatalf("base %+v", base)
	}
	if len(head) != 2 || head[1].Text != "new" || strings.HasPrefix(head[1].Text, "+") {
		t.Fatalf("head %+v", head)
	}
}

func TestPageFrameNamesTheKind(t *testing.T) {
	got := pageFrame("summary", "Indexed Java change", "adds A", [][2]string{{"files", "1 files"}}, "", "up/down line · space next · v view · r decision · q quit", 1, 4, 40, 12)
	if !strings.Contains(got, "summary") || !strings.Contains(got, "1/4") || !strings.Contains(got, "adds A") {
		t.Fatalf("page %s", got)
	}
}

func TestNoDiffHasNoGutter(t *testing.T) {
	got := hunkFrame("A.java", 2, 4, 1, "adds A", "DIFF", "up/down line · space next · v view · r decision · q quit", nil, 0, 40, 10)
	if !strings.Contains(got, "no diff") || strings.Contains(got, "+") {
		t.Fatalf("empty %s", got)
	}
}

func TestHunkBlankDiffLine(t *testing.T) {
	diff := "@@ -1,2 +1,3 @@\n \n-old\n+new\n"
	rows := hunkRows(diff, "DIFF")
	if len(rows) != 3 || rows[0].Sign != " " || rows[0].Text != "" {
		t.Fatalf("blank row %+v", rows[0])
	}
}

func TestHunkBasePureAdditionEmpty(t *testing.T) {
	diff := "@@ -0,0 +1,2 @@\n+one\n+two\n"
	base := hunkRows(diff, "BASE")
	head := hunkRows(diff, "HEAD")
	if len(base) != 0 {
		t.Fatalf("base %+v", base)
	}
	if len(head) != 2 {
		t.Fatalf("head %+v", head)
	}
	got := hunkFrame("A.java", 1, 1, 1, "add", "BASE", browseFooter, base, 0, 40, 8)
	if strings.Contains(got, "no diff") {
		t.Fatalf("base %s", got)
	}
}

func TestPageSummaryFactsFromTail(t *testing.T) {
	body := "Title\nline two\nline three\n1 files\naaa\nbbb\nFACT"
	scroll := pageScrollContent(strings.Join(strings.Split(body, "\n")[1:len(strings.Split(body, "\n"))-4], "\n"), "Title", [][2]string{
		{"files", "1 files"}, {"base", "aaa"}, {"head", "bbb"}, {"author", "FACT"},
	}, "", 40)
	got := paintPageFrame("summary", "Title", scroll, 0, browseFooter, 1, 1, 40, 14)
	if !strings.Contains(got, "line two") || !strings.Contains(got, "line three") || !strings.Contains(got, "files  1 files") {
		t.Fatalf("summary page %s", got)
	}
	if strings.Contains(got, "files  line two") {
		t.Fatalf("mislabeled summary %s", got)
	}
}

func TestNoDiffInBaseMode(t *testing.T) {
	got := hunkFrame("E.java", 1, 1, 1, "none", "BASE", browseFooter, nil, 0, 40, 10)
	if !strings.Contains(got, "no diff") {
		t.Fatalf("base no diff %s", got)
	}
}

func TestTitleAtMostTwoDisplayLines(t *testing.T) {
	long := strings.Repeat("W", 80)
	got := titleDisplayLines(long, 10)
	if len(got) != 2 {
		t.Fatalf("lines %d: %#v", len(got), got)
	}
	frame := paintPageFrame("summary", long, nil, 0, browseFooter, 1, 1, 10, 8)
	for i, line := range strings.Split(frame, "\n") {
		if i >= 1 && i <= 2 && len(line) > 10 {
			t.Fatalf("row %d over width: %q", i, line)
		}
	}
}

func TestTopLineKeepsIndex(t *testing.T) {
	path := strings.Repeat("LongFileName", 6) + ".java"
	got := topLine(path, 1, 2, 20)
	if !strings.Contains(got, "1/2") {
		t.Fatalf("index lost %q", got)
	}
}

func TestPaintPageFrameShortHeights(t *testing.T) {
	got := paintPageFrame("summary", "t", nil, 0, browseFooter, 1, 1, 10, 1)
	if strings.Count(got, "\n") != 0 || !strings.Contains(got, "1/1") {
		t.Fatalf("h1 %q", got)
	}
	got = paintPageFrame("summary", "t", nil, 0, browseFooter, 1, 1, 10, 2)
	if strings.Count(got, "\n") != 1 || !strings.Contains(got, "up/down") {
		t.Fatalf("h2 %q", got)
	}
}

func TestHunkFrameShortHeights(t *testing.T) {
	cases := []struct {
		h    int
		rows []hunkRow
	}{
		{1, nil},
		{2, nil},
		{1, []hunkRow{{Num: "1", Sign: " ", Text: "a", Src: 1, Side: "new"}}},
		{2, []hunkRow{{Num: "1", Sign: " ", Text: "a", Src: 1, Side: "new"}}},
	}
	for _, tc := range cases {
		got := hunkFrame("A.java", 1, 1, 1, "agent", "DIFF", browseFooter, tc.rows, 0, 10, tc.h)
		if strings.Count(got, "\n") != tc.h-1 {
			t.Fatalf("h%d rows=%v got %q", tc.h, tc.rows == nil, got)
		}
	}
}

func TestWrapLongLine(t *testing.T) {
	long := strings.Repeat("x", 50)
	parts := flattenWrap([]string{long}, 20)
	if len(parts) != 3 || parts[0] != strings.Repeat("x", 20) || parts[2] != strings.Repeat("x", 10) {
		t.Fatalf("wrap %+v", parts)
	}
}

func joinHunkBody(lines []string, gutterW int) string {
	var b strings.Builder
	for _, line := range lines {
		b.WriteString(skipCells(stripANSI(line), gutterW))
	}
	return b.String()
}

func skipCells(s string, cells int) string {
	for cells > 0 && s != "" {
		cluster, cw := ansi.FirstGraphemeCluster(s, ansi.GraphemeWidth)
		if cw > cells {
			break
		}
		cells -= cw
		s = s[len(cluster):]
	}
	return s
}

func TestHunkHardWrapPreservesSource(t *testing.T) {
	const width = 11
	src := "\tw1"
	want := normalizeHunkText(src)
	addStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
	delStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
	diffRow := hunkRow{Num: "1", Sign: " ", Text: src, Src: 1, Side: "new"}
	gutterW := lipgloss.Width(fmt.Sprintf("%-3s %s ", diffRow.Num, diffRow.Sign))
	diffLines := renderHunkRowWrapped(diffRow, "DIFF", width, addStyle, delStyle)
	if got := joinHunkBody(diffLines, gutterW); got != want {
		t.Fatalf("diff body %q want %q lines %v", got, want, diffLines)
	}
	baseRow := hunkRow{Num: "40", Text: src, Src: 40, Side: "old"}
	wantBase := normalizeHunkText("40 " + src)
	var baseBody strings.Builder
	for _, line := range renderHunkRowWrapped(baseRow, "BASE", width, addStyle, delStyle) {
		baseBody.WriteString(stripANSI(line))
	}
	if baseBody.String() != wantBase {
		t.Fatalf("base body %q want %q", baseBody.String(), wantBase)
	}
}

func TestHunkNarrowGutterClips(t *testing.T) {
	const width = 6
	addStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
	delStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
	row := hunkRow{Num: "1234", Sign: "+", Text: "src", Added: true, Src: 1, Side: "new"}
	lines := renderHunkRowWrapped(row, "DIFF", width, addStyle, delStyle)
	for i, line := range lines {
		if w := lipgloss.Width(stripANSI(line)); w > width {
			t.Fatalf("line %d width %d > %d: %q", i, w, width, line)
		}
	}
	got := hunkFrame("p", 1, 1, 1, "a", "DIFF", browseFooter, []hunkRow{row}, 0, width, 4)
	for i, line := range strings.Split(got, "\n") {
		if w := lipgloss.Width(stripANSI(line)); w > width {
			t.Fatalf("frame line %d width %d > %d: %q", i, w, width, line)
		}
	}
}

func TestHunkFrameTabWrapsByCells(t *testing.T) {
	const width = 9
	footer := "END"
	tabBody := "\tZ"
	rows := []hunkRow{
		{Num: "1", Sign: " ", Text: tabBody, Src: 1, Side: "new"},
		{Num: "2", Sign: "+", Text: tabBody, Added: true, Src: 2, Side: "new"},
	}
	got := hunkFrame("p", 1, 1, 1, "ag", "DIFF", footer, rows, 0, width, 6)
	split := strings.Split(got, "\n")
	if len(split) != 6 || !strings.Contains(split[len(split)-1], "DIFF ·") {
		t.Fatalf("footer not last: %q", got)
	}
	for i, line := range split {
		if w := lipgloss.Width(line); w > width {
			t.Fatalf("line %d width %d > %d: %q", i, w, width, line)
		}
	}
	addStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
	delStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
	ctxLines := renderHunkRowWrapped(rows[0], "DIFF", width, addStyle, delStyle)
	addLines := renderHunkRowWrapped(rows[1], "DIFF", width, addStyle, delStyle)
	if len(ctxLines) != len(addLines) {
		t.Fatalf("wrap lines ctx %d add %d", len(ctxLines), len(addLines))
	}
	expanded := strings.Repeat(" ", 4) + "Z"
	if lipgloss.Width(expanded) != 5 {
		t.Fatalf("expanded tab %d", lipgloss.Width(expanded))
	}
	for i := range ctxLines {
		ctxW := lipgloss.Width(stripANSI(ctxLines[i]))
		addW := lipgloss.Width(stripANSI(addLines[i]))
		if ctxW != addW {
			t.Fatalf("row %d ctx %d add %d", i, ctxW, addW)
		}
	}
}
