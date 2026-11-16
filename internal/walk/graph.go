package walk

import (
	"fmt"
	"sort"

	"github.com/jedrz/changegraph/internal/review"
)

// SideText is one snapshot side of a changed Java file.
type SideText struct {
	Hash string
	Text string
}

// Indexed is one changed path. Symbols are the names later packed for the model.
type Indexed struct {
	Path    string
	Before  *SideText
	After   *SideText
	Symbols []string
}

// BaseGraph builds the review graph for one snapshot. Ids follow sorted paths.
// Hunks are not nodes. Assessments stay not_analyzed.
func BaseGraph(snap review.SnapshotRef, files []Indexed) review.Graph {
	sorted := append([]Indexed(nil), files...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Path < sorted[j].Path })
	prov := review.Provenance{
		AuthorKind:    review.AuthorTool,
		AuthorID:      "index",
		SchemaVersion: "1.0",
		Snapshot:      snap,
		Status:        review.StatusFact,
	}
	g := review.Graph{
		SchemaVersion: "1.0",
		GraphID:       "g-indexed",
		Snapshot:      snap,
		Completeness:  "partial",
		Nodes: []review.Node{{
			ID:         "ch",
			Type:       review.NodeTypeChange,
			Title:      "Indexed Java change",
			Summary:    fmt.Sprintf("%d Java files between %s and %s", len(sorted), snap.BaseSHA, snap.HeadSHA),
			Provenance: prov,
		}},
	}
	for i, file := range sorted {
		id := fmt.Sprintf("f%d", i+1)
		node := review.Node{
			ID: review.NodeID(id), Type: review.NodeTypeBehavior, Title: file.Path, Provenance: prov,
		}
		if file.Before != nil {
			ref := sideRef(snap, review.SideBase, file.Path, file.Before.Hash)
			node.Before = &ref
		}
		if file.After != nil {
			ref := sideRef(snap, review.SideHead, file.Path, file.After.Hash)
			node.After = &ref
		}
		g.Nodes = append(g.Nodes, node)
		g.Edges = append(g.Edges, review.Edge{
			ID:         review.EdgeID("edge-ch-affects-" + id),
			FromID:     "ch",
			Relation:   "affects",
			ToID:       review.NodeID(id),
			Provenance: prov,
		})
	}
	for _, dim := range review.RequiredAssessmentDimensions() {
		g.Assessments = append(g.Assessments, review.Assessment{Dimension: dim, Status: review.ImpactNotAnalyzed})
	}
	return g
}

func sideRef(snap review.SnapshotRef, side review.Side, path, hash string) review.SourceRef {
	return review.SourceRef{Snapshot: snap, Side: side, Path: path, ContentHash: hash}
}