package walk

import (
	"testing"

	"github.com/jedrz/changegraph/internal/review"
)

func TestBaseGraph(t *testing.T) {
	snap := review.SnapshotRef{RepoID: "repo", BaseSHA: "aaa", HeadSHA: "bbb"}
	g := BaseGraph(snap, []Indexed{
		{Path: "b/B.java", After: &SideText{Hash: "hb", Text: "class B {}"}},
		{Path: "a/A.java", Before: &SideText{Hash: "ha0", Text: "class A {}"}, After: &SideText{Hash: "ha1", Text: "class A { int x; }"}},
	})
	if g.GraphID != "g-indexed" || len(g.Nodes) != 3 || len(g.Assessments) != 6 {
		t.Fatalf("shape %+v nodes %d assessments %d", g.GraphID, len(g.Nodes), len(g.Assessments))
	}
	if g.Nodes[0].ID != "ch" || g.Nodes[0].Type != review.NodeTypeChange || g.Nodes[0].Title != "Indexed Java change" {
		t.Fatalf("change %+v", g.Nodes[0])
	}
	if g.Nodes[0].Summary != "2 Java files between aaa and bbb" {
		t.Fatalf("summary %q", g.Nodes[0].Summary)
	}
	if g.Nodes[1].ID != "f1" || g.Nodes[1].Title != "a/A.java" || g.Nodes[1].Before.Side != review.SideBase || g.Nodes[1].After.ContentHash != "ha1" {
		t.Fatalf("f1 %+v", g.Nodes[1])
	}
	if g.Nodes[2].ID != "f2" || g.Nodes[2].Before != nil || g.Nodes[2].After.Side != review.SideHead {
		t.Fatalf("f2 %+v", g.Nodes[2])
	}
	if g.Nodes[1].Provenance.AuthorKind != review.AuthorTool || g.Nodes[1].Provenance.Status != review.StatusFact {
		t.Fatalf("provenance %+v", g.Nodes[1].Provenance)
	}
	if len(g.Edges) != 2 || g.Edges[0].FromID != "ch" || g.Edges[0].Relation != "affects" || g.Edges[0].ToID != "f1" {
		t.Fatalf("edges %+v", g.Edges)
	}
	for _, a := range g.Assessments {
		if a.Status != review.ImpactNotAnalyzed {
			t.Fatalf("assessment %+v", a)
		}
	}
	for _, n := range g.Nodes {
		if n.Type == review.NodeTypeArchitecture {
			t.Fatal("architecture node")
		}
	}
	if diags := review.ValidateStructure(g); len(diags) != 0 {
		t.Fatalf("diags %+v", diags)
	}
	empty := BaseGraph(snap, nil)
	if len(empty.Nodes) != 1 || empty.Nodes[0].Summary != "0 Java files between aaa and bbb" {
		t.Fatalf("empty %+v", empty.Nodes)
	}
}