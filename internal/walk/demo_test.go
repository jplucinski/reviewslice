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
	if blobs["f1"].Before != demoOrderBefore || blobs["f1"].After != demoOrderAfter || blobs["f2"].After != demoServiceAfter || blobs["f2"].Before != "" {
		t.Fatalf("blobs %+v", blobs)
	}
	f1, f2 := g.Nodes[4], g.Nodes[5]
	if f1.ID != "f1" || f1.Before.ContentHash != sha256Sum([]byte(demoOrderBefore)) || f1.After.ContentHash != sha256Sum([]byte(demoOrderAfter)) {
		t.Fatalf("f1 hashes %+v", f1)
	}
	if f2.ID != "f2" || f2.Before != nil || f2.After.ContentHash != sha256Sum([]byte(demoServiceAfter)) {
		t.Fatalf("f2 %+v", f2)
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
	want := []CardKind{CardSummary, CardRisk, CardQuestion, CardHunk, CardHunk, CardDecision}
	if len(cards) != len(want) {
		t.Fatalf("cards %d %+v", len(cards), cardScript(cards))
	}
	for i, kind := range want {
		if cards[i].Kind != kind {
			t.Fatalf("card %d %+v", i, cards[i])
		}
	}
	if cards[0].Body != "Demo\nPole total i nowy OrderService.\n2 files\nbase0001\nhead0001\nFACT" {
		t.Fatalf("summary %q", cards[0].Body)
	}
	if cards[1].Title != "Null z load" || cards[1].NodeID != "risk-1" {
		t.Fatalf("risk %+v", cards[1])
	}
	if cards[2].Title != "Jednostka total" || cards[2].Body != "Jednostka total\nCzy Order.total jest w groszach?" {
		t.Fatalf("question %+v", cards[2])
	}
	if cards[3].Path != "Order.java" || cards[3].Hunk != 1 || !strings.Contains(cards[3].Diff, "@@") || !strings.Contains(cards[3].Diff, "+    int total;") {
		t.Fatalf("order hunk %+v", cards[3])
	}
	if cards[4].Path != "OrderService.java" || cards[4].Hunk != 2 || !strings.Contains(cards[4].Diff, "+class OrderService {") || !strings.Contains(cards[4].Diff, "+        return new Order();") {
		t.Fatalf("service hunk %+v", cards[4])
	}
	if cards[5].Title != "Demo" || cards[5].NodeID != "ch" {
		t.Fatalf("decision %+v", cards[5])
	}
}

func cardScript(cards []Card) []CardKind {
	out := make([]CardKind, len(cards))
	for i, c := range cards {
		out[i] = c.Kind
	}
	return out
}
