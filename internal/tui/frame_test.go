package tui

import (
	"strings"
	"testing"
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