package walk

import (
	"fmt"

	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source/guard"
)

// ApplyGuardFindings clones g's node/edge slices and appends TOOL/FACT risk nodes
// for every deterministic guard finding. Findings matching a behavior file attach
// to that file node; all others attach to the root change node ("ch").
func ApplyGuardFindings(g review.Graph, findings []guard.Finding) review.Graph {
	if len(findings) == 0 {
		return g
	}
	out := g
	out.Nodes = append([]review.Node(nil), g.Nodes...)
	out.Edges = append([]review.Edge(nil), g.Edges...)

	fileNode := map[string]review.NodeID{}
	for _, n := range out.Nodes {
		if n.Type == review.NodeTypeBehavior {
			fileNode[n.Title] = n.ID
		}
	}

	prov := review.Provenance{
		AuthorKind:    review.AuthorTool,
		AuthorID:      "guard",
		SchemaVersion: out.SchemaVersion,
		Snapshot:      out.Snapshot,
		Status:        review.StatusFact,
	}
	if prov.SchemaVersion == "" {
		prov.SchemaVersion = "1.0"
	}

	for i, f := range findings {
		id := review.NodeID(fmt.Sprintf("r-guard-%d", i+1))
		target := fileNode[f.Path]
		if target == "" {
			target = "ch"
		}
		out.Nodes = append(out.Nodes, review.Node{
			ID:         id,
			Type:       review.NodeTypeRisk,
			Subtype:    string(f.Code),
			Title:      fmt.Sprintf("%s: %s", f.Code, f.Path),
			Summary:    f.Detail,
			Provenance: prov,
		})
		out.Edges = append(out.Edges, review.Edge{
			ID:         review.EdgeID(fmt.Sprintf("edge-%s-escalates-%s", id, target)),
			FromID:     id,
			Relation:   "escalates",
			ToID:       target,
			Provenance: prov,
		})
	}
	return out
}
