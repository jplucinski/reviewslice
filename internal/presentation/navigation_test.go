package presentation_test

import (
	"reflect"
	"testing"

	"github.com/jedrz/changegraph/internal/presentation"
	"github.com/jedrz/changegraph/internal/review"
)

func TestPresentationDetail(t *testing.T) {
	t.Run("cycle", testCycleLink)
	t.Run("back", testBackRestoresPosition)
	t.Run("restore", testRestoreLensPosition)
	t.Run("wrong_hash", testWrongHashRejection)
	t.Run("base_head_while_checkout", testBaseHeadWhileCheckout)
	t.Run("not_run_without_manifest", testNotRunWithoutManifest)
}

func detailGraph() review.Graph {
	return review.Graph{
		SchemaVersion: "1.0",
		GraphID:       "g-detail",
		Nodes: []review.Node{
			{ID: "a", Type: review.NodeTypeBehavior, Title: "A"},
			{ID: "b", Type: review.NodeTypeBehavior, Title: "B"},
			{ID: "c", Type: review.NodeTypeBehavior, Title: "C"},
			{ID: "d", Type: review.NodeTypeBehavior, Title: "D"},
			{ID: "arch", Type: review.NodeTypeArchitecture, Title: "Arch"},
		},
		Edges: []review.Edge{
			{ID: "ab", FromID: "a", ToID: "b"},
			{ID: "ad", FromID: "a", ToID: "d"},
			{ID: "bc", FromID: "b", ToID: "c"},
			{ID: "ca", FromID: "c", ToID: "a"},
		},
	}
}

func testCycleLink(t *testing.T) {
	g := detailGraph()
	start := presentation.NavigationState{
		Lens:      "behavior",
		Graph:     g,
		GraphPath: []review.NodeID{"a", "b", "c"},
		Focus:     "c",
		Scroll:    2,
	}
	pathBefore := append([]review.NodeID(nil), start.GraphPath...)

	got, err := presentation.Navigate(start, presentation.NavigationCommand{
		Kind:   presentation.NavEnter,
		NodeID: "a",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(start.GraphPath, pathBefore) {
		t.Fatalf("Navigate mutated graph path: %v", start.GraphPath)
	}
	if got.Cycle == nil {
		t.Fatal("cycle link missing")
	}
	if got.Cycle.From != "c" || got.Cycle.To != "a" {
		t.Fatalf("cycle link = %+v", got.Cycle)
	}
	if got.Cycle.To != got.GraphPath[0] {
		t.Fatalf("cycle target %s is not the known path node %s", got.Cycle.To, got.GraphPath[0])
	}
	if !reflect.DeepEqual(got.GraphPath, []review.NodeID{"a", "b", "c"}) {
		t.Fatalf("graph path expanded: %v", got.GraphPath)
	}
	for _, id := range got.GraphPath {
		if id == "d" {
			t.Fatal("cycle expanded a child of the known node")
		}
	}
	if nodeCount(got.Graph, "a") != 1 || nodeTitle(got.Graph, got.Cycle.To) != "A" {
		t.Fatalf("cycle did not reuse node a: %+v", got.Graph.Nodes)
	}
	if len(got.Graph.Nodes) != len(g.Nodes) {
		t.Fatalf("graph nodes = %d, want %d", len(got.Graph.Nodes), len(g.Nodes))
	}
}

func testBackRestoresPosition(t *testing.T) {
	g := detailGraph()
	start := presentation.NavigationState{
		Lens:      "behavior",
		Graph:     g,
		GraphPath: []review.NodeID{"a"},
		Focus:     "a",
		Scroll:    0,
	}
	scrolled, err := presentation.Navigate(start, presentation.NavigationCommand{
		Kind:   presentation.NavScroll,
		Scroll: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	if scrolled.Scroll != 5 || !reflect.DeepEqual(scrolled.GraphPath, []review.NodeID{"a"}) {
		t.Fatalf("scroll changed path or scroll: %+v", scrolled)
	}

	entered, err := presentation.Navigate(scrolled, presentation.NavigationCommand{
		Kind:   presentation.NavEnter,
		NodeID: "b",
	})
	if err != nil {
		t.Fatal(err)
	}
	if entered.Focus != "b" || entered.Scroll != 0 {
		t.Fatalf("entered focus/scroll = %s/%d", entered.Focus, entered.Scroll)
	}
	if !reflect.DeepEqual(entered.GraphPath, []review.NodeID{"a", "b"}) {
		t.Fatalf("graph path = %v", entered.GraphPath)
	}
	if len(entered.History) != 1 {
		t.Fatalf("history = %+v", entered.History)
	}
	if reflect.DeepEqual(historyFocuses(entered.History), entered.GraphPath) {
		t.Fatal("history collapsed into the graph path")
	}
	if entered.History[0].Focus != "a" || entered.History[0].Scroll != 5 || entered.History[0].Lens != "behavior" {
		t.Fatalf("saved history = %+v", entered.History[0])
	}

	got, err := presentation.Navigate(entered, presentation.NavigationCommand{Kind: presentation.NavBack})
	if err != nil {
		t.Fatal(err)
	}
	if got.Lens != "behavior" || got.Focus != "a" || got.Scroll != 5 {
		t.Fatalf("restored lens/focus/scroll = %s/%s/%d", got.Lens, got.Focus, got.Scroll)
	}
	if !reflect.DeepEqual(got.GraphPath, []review.NodeID{"a"}) {
		t.Fatalf("restored graph path = %v", got.GraphPath)
	}
	if len(got.History) != 0 {
		t.Fatalf("history after back = %+v", got.History)
	}
	if got.Focus != scrolled.Focus || nodeCount(got.Graph, got.Focus) != 1 {
		t.Fatalf("back duplicated node %s", got.Focus)
	}
	if nodeTitle(got.Graph, got.Focus) != "A" {
		t.Fatalf("restored node title = %s", nodeTitle(got.Graph, got.Focus))
	}
}

func testRestoreLensPosition(t *testing.T) {
	g := detailGraph()
	start := presentation.NavigationState{
		Lens:      "behavior",
		Graph:     g,
		GraphPath: []review.NodeID{"a"},
		Focus:     "a",
		Scroll:    9,
	}
	left, err := presentation.Navigate(start, presentation.NavigationCommand{
		Kind:   presentation.NavLens,
		Lens:   "architecture",
		NodeID: "arch",
	})
	if err != nil {
		t.Fatal(err)
	}
	if left.Lens != "architecture" || left.Focus != "arch" || left.Scroll != 0 {
		t.Fatalf("other lens = %s/%s/%d", left.Lens, left.Focus, left.Scroll)
	}
	if len(left.History) != 1 {
		t.Fatalf("history = %+v", left.History)
	}

	got, err := presentation.Navigate(left, presentation.NavigationCommand{
		Kind: presentation.NavRestore,
		Lens: "behavior",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.History) != len(left.History) {
		t.Fatalf("restore popped history: before %d after %d", len(left.History), len(got.History))
	}
	if got.Lens != "behavior" || got.Focus != "a" || got.Scroll != 9 {
		t.Fatalf("restored lens position = %s/%s/%d", got.Lens, got.Focus, got.Scroll)
	}
	if !reflect.DeepEqual(got.GraphPath, []review.NodeID{"a"}) {
		t.Fatalf("restored graph path = %v", got.GraphPath)
	}
	if got.Focus != start.Focus || nodeCount(got.Graph, "a") != 1 || nodeTitle(got.Graph, got.Focus) != "A" {
		t.Fatalf("restore lost shared node identity: focus %s", got.Focus)
	}
}

func nodeCount(g review.Graph, id review.NodeID) int {
	n := 0
	for _, node := range g.Nodes {
		if node.ID == id {
			n++
		}
	}
	return n
}

func nodeTitle(g review.Graph, id review.NodeID) string {
	for _, node := range g.Nodes {
		if node.ID == id {
			return node.Title
		}
	}
	return ""
}

func historyFocuses(entries []presentation.HistoryEntry) []review.NodeID {
	out := make([]review.NodeID, len(entries))
	for i, entry := range entries {
		out[i] = entry.Focus
	}
	return out
}
