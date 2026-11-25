package walk

import "testing"

func TestAlignPairsEqualLinesAndBlanksTheOtherSide(t *testing.T) {
	lines := Align("a\nb\nc\n", "a\nB\nc\n")
	if len(lines) != 4 {
		t.Fatalf("len %d", len(lines))
	}
	if lines[0].Kind != LineSame || lines[0].Before != "a" || lines[0].After != "a" {
		t.Fatalf("same %+v", lines[0])
	}
	if lines[1].Kind != LineDelete || lines[1].Before != "b" || lines[1].After != "" {
		t.Fatalf("delete %+v", lines[1])
	}
	if lines[2].Kind != LineInsert || lines[2].Before != "" || lines[2].After != "B" {
		t.Fatalf("insert %+v", lines[2])
	}
	if lines[3].Kind != LineSame || lines[3].Before != "c" {
		t.Fatalf("tail %+v", lines[3])
	}
	if FirstChange(lines) != 1 {
		t.Fatalf("first %d", FirstChange(lines))
	}
	same := Align("a\n", "a\n")
	if FirstChange(same) != 0 || same[0].Kind != LineSame {
		t.Fatalf("unchanged %+v", same)
	}
}
