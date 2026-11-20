package walk

import (
	"strings"
	"testing"

	"github.com/jedrz/changegraph/internal/review"
)

func TestDeck(t *testing.T) {
	snap := review.SnapshotRef{RepoID: "repo", BaseSHA: "aaa", HeadSHA: "bbb"}
	before := "a\nb\nc\n"
	after := "a\nB\nc\n"
	g := BaseGraph(snap, []Indexed{{Path: "A.java", Before: &SideText{Hash: "0", Text: before}, After: &SideText{Hash: "1", Text: after}}})
	g.Nodes[0].Summary = "adds a field"
	g.Nodes[1].Summary = "field B\nmore"
	g.Nodes = append(g.Nodes, review.Node{ID: "r1", Type: review.NodeTypeRisk, Title: "race", Summary: "map"})
	g.Edges = append(g.Edges, review.Edge{FromID: "r1", Relation: "supports", ToID: "f1"})
	cards := Deck(g, map[string]Blob{"f1": {Before: before, After: after}}, 40, 12)
	if cards[0].Kind != "summary" || !strings.Contains(cards[0].Body, "adds a field") {
		t.Fatalf("first %+v", cards[0])
	}
	if cards[1].Kind != "risk" || cards[len(cards)-1].Kind != "decision" || cards[len(cards)-1].NodeID != "ch" {
		t.Fatalf("ends %+v %+v", cards[1], cards[len(cards)-1])
	}
	var hunk Card
	for _, c := range cards {
		if c.Kind == "hunk" && strings.Contains(c.Diff, "B") {
			hunk = c
		}
	}
	if hunk.Path != "A.java" || !strings.Contains(hunk.Body, "field B") || !strings.Contains(hunk.Diff, "@@") {
		t.Fatalf("hunk %+v", hunk)
	}
	tall := strings.Repeat("same\n", 5) + "old\n" + strings.Repeat("same\n", 5)
	changed := strings.Repeat("same\n", 5) + "new\n" + strings.Repeat("same\n", 5)
	wide := BaseGraph(snap, []Indexed{{Path: "W.java", Before: &SideText{Hash: "a", Text: tall}, After: &SideText{Hash: "b", Text: changed}}})
	wide.Nodes[1].Summary = "wrap"
	parts := Deck(wide, map[string]Blob{"f1": {Before: tall, After: changed}}, 20, 8)
	var cont int
	for _, c := range parts {
		if c.Kind == "hunk" && c.Cont {
			cont++
			if !strings.Contains(c.Body, "ciąg dalszy") {
				t.Fatalf("cont %+v", c)
			}
		}
	}
	if cont == 0 {
		t.Fatal("tall hunk stayed one card")
	}
	var contHunk Card
	for _, c := range parts {
		if c.Kind == "hunk" && c.Cont {
			contHunk = c
			break
		}
	}
	if contHunk.SourceLine == 1 {
		t.Fatalf("continuation SourceLine should track file line, got %+v", contHunk)
	}
	if contHunk.SourceLine < 6 {
		t.Fatalf("continuation SourceLine too early %+v", contHunk)
	}
	none := Deck(BaseGraph(snap, nil), nil, 40, 12)
	if len(none) != 2 || none[0].Kind != "summary" || none[1].Kind != "decision" {
		t.Fatalf("empty %+v", none)
	}
	bad := Deck(g, map[string]Blob{"f1": {Err: "hash mismatch"}}, 40, 12)
	sawErr := false
	for _, c := range bad {
		if c.Kind == "error" && strings.Contains(c.Body, "hash mismatch") {
			sawErr = true
		}
	}
	if !sawErr {
		t.Fatal("hash error missing")
	}
	noBlob := Deck(g, map[string]Blob{}, 40, 12)
	sawMissing := false
	for _, c := range noBlob {
		if c.Kind == "hunk" && c.Path == "A.java" {
			t.Fatal("hunk for missing blob")
		}
		if c.Kind == "error" && strings.Contains(c.Body, "missing blob") && c.Path == "A.java" {
			sawMissing = true
		}
	}
	if !sawMissing {
		t.Fatal("brak blobu error missing")
	}
	anchor := Anchor{Kind: "hunk", NodeID: "f1", Path: "A.java", Hunk: hunk.Hunk, Line: hunk.SourceLine}
	if Find(cards, anchor) < 0 {
		t.Fatal("anchor missed")
	}
}