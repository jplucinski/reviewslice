package walk

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/jedrz/changegraph/internal/review"
)

func TestDemoReview(t *testing.T) {
	g, blobs := DemoReview()
	if g.GraphID != "g-demo" || g.Snapshot.RepoID != "demo" || g.Snapshot.BaseSHA != "base0001" || g.Snapshot.HeadSHA != "head0001" {
		t.Fatalf("identity %+v", g.Snapshot)
	}
	if diags := review.ValidateStructure(g); len(diags) != 0 {
		t.Fatalf("diags %+v", diags)
	}
	if g.IntentProvenance() != review.StatusFact {
		t.Fatalf("intent %s", g.IntentProvenance())
	}
	if len(blobs) != 12 || blobs["f01"].Before == "" || !strings.Contains(blobs["f01"].After, "int total;") || blobs["f02"].Before != "" {
		t.Fatalf("blobs %d", len(blobs))
	}
	var files int
	for _, n := range g.Nodes {
		if n.Type == review.NodeTypeBehavior {
			files++
		}
	}
	if files != 12 {
		t.Fatalf("files %d", files)
	}

	raw, err := json.Marshal(g)
	if err != nil {
		t.Fatal(err)
	}
	var back review.Graph
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if back.GraphID != g.GraphID || len(back.Nodes) != len(g.Nodes) || len(back.Assessments) != 6 {
		t.Fatalf("round trip %+v", back.GraphID)
	}
	again, err := json.Marshal(back)
	if err != nil {
		t.Fatal(err)
	}
	if string(again) != string(raw) {
		t.Fatal("json not stable")
	}

	cards := Deck(g, blobs, 80, 24)
	if len(cards) < 20 || cards[0].Kind != CardSummary || cards[len(cards)-1].Kind != CardDecision {
		t.Fatalf("cards %d %+v", len(cards), cardScript(cards))
	}
	if !strings.Contains(cards[0].Body, "Demo\n") || !strings.Contains(cards[0].Body, "12 files\nbase0001\nhead0001\nFACT") {
		t.Fatalf("summary %q", cards[0].Body)
	}
	if cards[1].Title != "Null z load" || cards[1].NodeID != "risk-01" {
		t.Fatalf("risk %+v", cards[1])
	}
	var order, tall bool
	for _, card := range cards {
		if card.Path == "Order.java" && strings.Contains(card.Diff, "+    int total;") {
			order = true
		}
		if card.Kind == CardHunk && len(strings.Split(card.Diff, "\n")) > 40 {
			tall = true
		}
	}
	if !order || !tall {
		t.Fatalf("order %v tall %v", order, tall)
	}
	if cards[len(cards)-1].Title != "Demo" || cards[len(cards)-1].NodeID != "ch" {
		t.Fatalf("decision %+v", cards[len(cards)-1])
	}
}

func cardScript(cards []Card) []CardKind {
	out := make([]CardKind, len(cards))
	for i, c := range cards {
		out[i] = c.Kind
	}
	return out
}
