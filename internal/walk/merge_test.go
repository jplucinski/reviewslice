package walk

import (
	"strings"
	"testing"

	"github.com/jedrz/changegraph/internal/review"
)

func TestMerge(t *testing.T) {
	snap := review.SnapshotRef{RepoID: "repo", BaseSHA: "aaa", HeadSHA: "bbb"}
	base := BaseGraph(snap, []Indexed{
		{Path: "a/A.java", Before: &SideText{Hash: "0"}, After: &SideText{Hash: "1"}},
		{Path: "b/B.java", After: &SideText{Hash: "2"}},
	})
	first, err := Merge(base, Note{
		Change: &NoteText{ID: "ch", Summary: "first line is the title\nrest"},
		Files:  []NoteFile{{ID: "f1", Summary: "A changed", Status: "interpretation"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	second, err := Merge(first, Note{
		Change: &NoteText{ID: "ch", Summary: "second wins"},
		Risks:  []NoteRisk{{ID: "r1", Title: "race", Summary: "shared map", TargetID: "f1", Status: "hypothesis"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	ch := nodeByID(t, second, "ch")
	if ch.Title != "second wins" || ch.Provenance.AuthorKind != review.AuthorAgent {
		t.Fatalf("change %+v", ch)
	}
	if nodeByID(t, second, "f1").Summary != "A changed" || nodeByID(t, second, "f1").Provenance.Status != review.StatusInterpretation {
		t.Fatal(nodeByID(t, second, "f1"))
	}
	if nodeByID(t, second, "f2").Provenance.AuthorKind != review.AuthorTool {
		t.Fatal("f2 provenance changed")
	}
	if !hasEdge(second, "r1", "supports", "f1") {
		t.Fatalf("edges %+v", second.Edges)
	}
	if _, err := Merge(second, Note{Risks: []NoteRisk{{ID: "f1", Title: "x", Summary: "x", TargetID: "ch", Status: "hypothesis"}}}); err == nil {
		t.Fatal("collision accepted")
	}
	failed := PutAnnotation(base, "batch_rejected", []string{"f2"})
	q := nodeByID(t, failed, "q-annotation")
	if !strings.HasPrefix(q.Summary, "batch_rejected") || !strings.Contains(q.Summary, "f2") || q.Provenance.AuthorKind != review.AuthorTool {
		t.Fatalf("question %+v", q)
	}
	if !hasEdge(failed, "ch", "raises_question", "q-annotation") {
		t.Fatal("question edge")
	}
	again := PutAnnotation(failed, "provider_error", nil)
	if countID(again, "q-annotation") != 1 || !strings.HasPrefix(nodeByID(t, again, "q-annotation").Summary, "provider_error") {
		t.Fatal("duplicated question")
	}
	if countID(DropAnnotation(again), "q-annotation") != 0 {
		t.Fatal("annotation stayed")
	}
	long := strings.Repeat("ą", 90)
	titled, err := Merge(base, Note{Change: &NoteText{ID: "ch", Summary: long}})
	if err != nil {
		t.Fatal(err)
	}
	if len([]rune(nodeByID(t, titled, "ch").Title)) != 80 {
		t.Fatal(nodeByID(t, titled, "ch").Title)
	}
}

func nodeByID(t *testing.T, g review.Graph, id string) review.Node {
	t.Helper()
	for _, n := range g.Nodes {
		if string(n.ID) == id {
			return n
		}
	}
	t.Fatalf("missing %s", id)
	return review.Node{}
}

func hasEdge(g review.Graph, from, rel, to string) bool {
	for _, e := range g.Edges {
		if string(e.FromID) == from && e.Relation == review.Relation(rel) && string(e.ToID) == to {
			return true
		}
	}
	return false
}

func countID(g review.Graph, id string) int {
	n := 0
	for _, node := range g.Nodes {
		if string(node.ID) == id {
			n++
		}
	}
	return n
}