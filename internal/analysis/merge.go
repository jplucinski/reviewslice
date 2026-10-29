package analysis

import (
	"errors"
	"fmt"

	"github.com/jedrz/changegraph/internal/review"
)

// ErrForgedHuman means a fragment tried to add human-authored provenance.
var ErrForgedHuman = errors.New("model cannot add HUMAN provenance")

// ErrForgedPassed means a fragment tried to add PASSED evidence without human review.
var ErrForgedPassed = errors.New("model cannot add PASSED evidence")

// MergeResult is the merged review graph and merge counters.
type MergeResult struct {
	Graph            review.Graph
	DedupedClaims    int
	DedupedEvidence  int
	ContradictsAdded int
}

// Merge combines validated fragments into the current graph.
// Claims and evidence dedupe by ID and source refs; conflicting claims stay linked with contradicts.
func Merge(current review.Graph, fragments []ValidatedFragment) (MergeResult, error) {
	out := cloneGraph(current)
	res := MergeResult{Graph: out}
	for fi, frag := range fragments {
		if err := rejectForged(frag.Graph); err != nil {
			return MergeResult{}, err
		}
		for _, n := range frag.Graph.Nodes {
			if n.Type == review.NodeTypeEvidence {
				if existing, ok := graphNode(out, n.ID); ok && evidenceSameSource(existing, n) {
					res.DedupedEvidence++
					continue
				}
			}
			if existing, ok := graphNode(out, n.ID); ok {
				if claimSame(existing, n) {
					res.DedupedClaims++
					mergeNodeSources(&out, n.ID, n.SourceRefs)
					continue
				}
				alt := n
				alt.ID = review.NodeID(fmt.Sprintf("%s/frag%d", n.ID, fi+1))
				out.Nodes = append(out.Nodes, alt)
				out.Edges = append(out.Edges, contradictsEdge(existing.ID, alt.ID, n.Provenance))
				res.ContradictsAdded++
				continue
			}
			out.Nodes = append(out.Nodes, n)
		}
		for _, e := range frag.Graph.Edges {
			if edgeEndpointsExist(out, e) && !edgeExists(out, e.ID) {
				out.Edges = append(out.Edges, e)
			}
		}
	}
	res.Graph = out
	return res, nil
}

func rejectForged(g review.Graph) error {
	for _, n := range g.Nodes {
		if n.Provenance.AuthorKind == review.AuthorHuman {
			return ErrForgedHuman
		}
		if n.Type == review.NodeTypeEvidence && review.EvidenceOutcome(n.Subtype) == review.OutcomePassed {
			return ErrForgedPassed
		}
	}
	return nil
}

func cloneGraph(g review.Graph) review.Graph {
	out := review.Graph{
		SchemaVersion: g.SchemaVersion,
		GraphID:       g.GraphID,
		Snapshot:      g.Snapshot,
		Completeness:  g.Completeness,
	}
	if len(g.Nodes) > 0 {
		out.Nodes = append([]review.Node(nil), g.Nodes...)
	}
	if len(g.Edges) > 0 {
		out.Edges = append([]review.Edge(nil), g.Edges...)
	}
	if len(g.Assessments) > 0 {
		out.Assessments = append([]review.Assessment(nil), g.Assessments...)
	}
	return out
}

func graphNode(g review.Graph, id review.NodeID) (review.Node, bool) {
	for _, n := range g.Nodes {
		if n.ID == id {
			return n, true
		}
	}
	return review.Node{}, false
}

func claimSame(a, b review.Node) bool {
	return a.Type == b.Type && a.Title == b.Title && a.Summary == b.Summary
}

func evidenceSameSource(a, b review.Node) bool {
	return sourceKey(a.SourceRefs) == sourceKey(b.SourceRefs)
}

func sourceKey(refs []review.SourceRef) string {
	if len(refs) == 0 {
		return ""
	}
	parts := make([]string, len(refs))
	for i, ref := range refs {
		parts[i] = ref.Path + "|" + string(ref.Side) + "|" + ref.ContentHash
	}
	for i := 0; i < len(parts); i++ {
		for j := i + 1; j < len(parts); j++ {
			if parts[j] < parts[i] {
				parts[i], parts[j] = parts[j], parts[i]
			}
		}
	}
	out := parts[0]
	for _, p := range parts[1:] {
		out += ";" + p
	}
	return out
}

func mergeNodeSources(g *review.Graph, id review.NodeID, refs []review.SourceRef) {
	for i := range g.Nodes {
		if g.Nodes[i].ID != id {
			continue
		}
		seen := map[string]bool{}
		for _, ref := range g.Nodes[i].SourceRefs {
			seen[ref.Path+"|"+string(ref.Side)+"|"+ref.ContentHash] = true
		}
		for _, ref := range refs {
			key := ref.Path + "|" + string(ref.Side) + "|" + ref.ContentHash
			if seen[key] {
				continue
			}
			g.Nodes[i].SourceRefs = append(g.Nodes[i].SourceRefs, ref)
			seen[key] = true
		}
		return
	}
}

func contradictsEdge(from, to review.NodeID, prov review.Provenance) review.Edge {
	return review.Edge{
		ID:         review.EdgeID("contradicts-" + string(from) + "-" + string(to)),
		FromID:     from,
		Relation:   "contradicts",
		ToID:       to,
		Provenance: prov,
	}
}

func edgeEndpointsExist(g review.Graph, e review.Edge) bool {
	_, fromOK := graphNode(g, e.FromID)
	_, toOK := graphNode(g, e.ToID)
	return fromOK && toOK
}

func edgeExists(g review.Graph, id review.EdgeID) bool {
	for _, e := range g.Edges {
		if e.ID == id {
			return true
		}
	}
	return false
}
