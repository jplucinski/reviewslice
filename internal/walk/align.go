package walk

import "strings"

type LineKind int

const (
	LineSame LineKind = iota
	LineDelete
	LineInsert
)

type AlignedLine struct {
	Before string
	After  string
	Kind   LineKind
}

func Align(before, after string) []AlignedLine {
	script := editScript(splitSide(before), splitSide(after))
	lines := make([]AlignedLine, 0, len(script))
	for _, e := range script {
		switch e.kind {
		case editEq:
			lines = append(lines, AlignedLine{Before: e.text, After: e.text, Kind: LineSame})
		case editDel:
			lines = append(lines, AlignedLine{Before: e.text, Kind: LineDelete})
		case editIns:
			lines = append(lines, AlignedLine{After: e.text, Kind: LineInsert})
		}
	}
	if len(lines) == 0 {
		return []AlignedLine{{Kind: LineSame}}
	}
	return lines
}

func FirstChange(lines []AlignedLine) int {
	for i, line := range lines {
		if line.Kind != LineSame {
			return i
		}
	}
	return 0
}

func splitSide(s string) []string {
	if s == "" {
		return nil
	}
	parts := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	return parts
}
