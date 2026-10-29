package analysis

import (
	"errors"
	"testing"
	"time"

	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
)

func TestMerge(t *testing.T) {
	snap := review.SnapshotRef{RepoID: "acme/payments", BaseSHA: "1111aaaa", HeadSHA: "2222bbbb"}
	ref := review.SourceRef{Snapshot: snap, Side: review.SideHead, Path: "src/Pay.java", ContentHash: "h1"}
	agent := review.Provenance{
		AuthorKind:    review.AuthorAgent,
		AuthorID:      "analysis",
		CreatedAt:     time.Now().UTC(),
		SchemaVersion: source.SchemaVersion,
		Snapshot:      snap,
		Status:        review.StatusHypothesis,
	}

	t.Run("dedup_same_id_and_source", func(t *testing.T) {
		current := review.Graph{
			SchemaVersion: source.SchemaVersion,
			GraphID:       "g1",
			Snapshot:      snap,
			Nodes: []review.Node{{
				ID: "claim-a", Type: review.NodeTypeBehavior, Title: "A", Summary: "same",
				SourceRefs: []review.SourceRef{ref}, Provenance: agent,
			}},
		}
		frag := ValidatedFragment{Graph: review.Graph{
			SchemaVersion: source.SchemaVersion,
			Snapshot:      snap,
			Nodes: []review.Node{{
				ID: "claim-a", Type: review.NodeTypeBehavior, Title: "A", Summary: "same",
				SourceRefs: []review.SourceRef{ref}, Provenance: agent,
			}},
		}}
		got, err := Merge(current, []ValidatedFragment{frag})
		if err != nil {
			t.Fatal(err)
		}
		if got.DedupedClaims != 1 || len(got.Graph.Nodes) != 1 {
			t.Fatalf("dedup = %d nodes = %d", got.DedupedClaims, len(got.Graph.Nodes))
		}
	})

	t.Run("contradicts_conflicting_claim", func(t *testing.T) {
		current := review.Graph{
			SchemaVersion: source.SchemaVersion,
			Snapshot:      snap,
			Nodes: []review.Node{{
				ID: "claim-a", Type: review.NodeTypeBehavior, Title: "A", Summary: "first",
				SourceRefs: []review.SourceRef{ref}, Provenance: agent,
			}},
		}
		frag := ValidatedFragment{Graph: review.Graph{
			SchemaVersion: source.SchemaVersion,
			Snapshot:      snap,
			Nodes: []review.Node{{
				ID: "claim-a", Type: review.NodeTypeBehavior, Title: "A", Summary: "second",
				SourceRefs: []review.SourceRef{ref}, Provenance: agent,
			}},
		}}
		got, err := Merge(current, []ValidatedFragment{frag})
		if err != nil {
			t.Fatal(err)
		}
		if got.ContradictsAdded != 1 || len(got.Graph.Nodes) != 2 {
			t.Fatalf("contradicts = %d nodes = %d", got.ContradictsAdded, len(got.Graph.Nodes))
		}
		if !hasRelation(got.Graph, "contradicts") {
			t.Fatal("missing contradicts edge")
		}
	})

	t.Run("rejects_human_provenance", func(t *testing.T) {
		human := agent
		human.AuthorKind = review.AuthorHuman
		frag := ValidatedFragment{Graph: review.Graph{
			SchemaVersion: source.SchemaVersion,
			Snapshot:      snap,
			Nodes:         []review.Node{{ID: "x", Type: review.NodeTypeBehavior, Provenance: human}},
		}}
		_, err := Merge(review.Graph{SchemaVersion: source.SchemaVersion, Snapshot: snap}, []ValidatedFragment{frag})
		if !errors.Is(err, ErrForgedHuman) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("rejects_passed_evidence", func(t *testing.T) {
		frag := ValidatedFragment{Graph: review.Graph{
			SchemaVersion: source.SchemaVersion,
			Snapshot:      snap,
			Nodes: []review.Node{{
				ID: "ev1", Type: review.NodeTypeEvidence, Subtype: string(review.OutcomePassed),
				Summary: "exec-1", Provenance: agent,
			}},
		}}
		_, err := Merge(review.Graph{SchemaVersion: source.SchemaVersion, Snapshot: snap}, []ValidatedFragment{frag})
		if !errors.Is(err, ErrForgedPassed) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("dedup_evidence_by_source", func(t *testing.T) {
		current := review.Graph{
			SchemaVersion: source.SchemaVersion,
			Snapshot:      snap,
			Nodes: []review.Node{{
				ID: "ev1", Type: review.NodeTypeEvidence, Subtype: string(review.OutcomeUnknown),
				SourceRefs: []review.SourceRef{ref}, Provenance: agent,
			}},
		}
		frag := ValidatedFragment{Graph: review.Graph{
			SchemaVersion: source.SchemaVersion,
			Snapshot:      snap,
			Nodes: []review.Node{{
				ID: "ev1", Type: review.NodeTypeEvidence, Subtype: string(review.OutcomeUnknown),
				SourceRefs: []review.SourceRef{ref}, Provenance: agent,
			}},
		}}
		got, err := Merge(current, []ValidatedFragment{frag})
		if err != nil {
			t.Fatal(err)
		}
		if got.DedupedEvidence != 1 || len(got.Graph.Nodes) != 1 {
			t.Fatalf("dedup evidence = %d nodes = %d", got.DedupedEvidence, len(got.Graph.Nodes))
		}
	})
}

func hasRelation(g review.Graph, rel review.Relation) bool {
	for _, e := range g.Edges {
		if e.Relation == rel {
			return true
		}
	}
	return false
}
