package presentation_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/presentation"
	"github.com/jedrz/changegraph/internal/review"
)

type stubViewSource struct {
	agg     engine.SessionAggregate
	actions []string
}

func (s stubViewSource) LoadAggregate(_ context.Context, id engine.SessionID) (engine.SessionAggregate, error) {
	if s.agg.ID != id {
		return engine.SessionAggregate{}, nil
	}
	return s.agg, nil
}

func (s stubViewSource) AllowedActions(context.Context, engine.SessionAggregate) ([]string, error) {
	return append([]string(nil), s.actions...), nil
}

func fixtureGraph() review.Graph {
	snap := review.SnapshotRef{RepoID: "repo", BaseSHA: "base", HeadSHA: "head"}
	return review.Graph{
		SchemaVersion: "1.0",
		GraphID:       "g1",
		Snapshot:      snap,
		Nodes: []review.Node{
			{ID: "chg-1", Type: review.NodeTypeChange, Title: "Payment change", Provenance: review.Provenance{Status: review.StatusFact}},
			{ID: "beh-1", Type: review.NodeTypeBehavior, Title: "Retry policy", Provenance: review.Provenance{Status: review.StatusInterpretation}},
			{ID: "beh-2", Type: review.NodeTypeBehavior, Title: "Timeout", Provenance: review.Provenance{Status: review.StatusHypothesis}},
			{ID: "ev-1", Type: review.NodeTypeEvidence, Title: "Test log", Provenance: review.Provenance{Status: review.StatusFact}},
		},
		Edges: []review.Edge{
			{ID: "e1", FromID: "chg-1", Relation: "motivates", ToID: "beh-1"},
			{ID: "e2", FromID: "beh-1", Relation: "verifies", ToID: "ev-1"},
			{ID: "e3", FromID: "chg-1", Relation: "motivates", ToID: "beh-2"},
		},
		Assessments: []review.Assessment{
			{Dimension: review.DimBehavior, Status: review.ImpactAffected, Rationale: "retry changed"},
		},
	}
}

func TestView(t *testing.T) {
	ctx := context.Background()
	snap := review.SnapshotRef{RepoID: "repo", BaseSHA: "base", HeadSHA: "head"}
	graph := fixtureGraph()
	src := stubViewSource{
		agg: engine.SessionAggregate{
			ID: "sess-1", Version: 3, State: engine.SessionInReview, Snapshot: snap, Graph: graph,
		},
		actions: []string{"record_decision", "record_visit", "record_feedback"},
	}
	svc := presentation.New(src)

	t.Run("lens_preserves_identity_and_assessment", func(t *testing.T) {
		got, err := svc.GetView(ctx, presentation.ViewQuery{
			SessionID: "sess-1", Lens: "behavior", Limit: 10,
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Roots) != 2 || got.Roots[0].ID != "beh-1" || got.Roots[1].ID != "beh-2" {
			t.Fatalf("roots = %+v", got.Roots)
		}
		if got.Entries[0].Node.ID != "beh-1" || got.Entries[0].Provenance != review.StatusInterpretation {
			t.Fatalf("entry = %+v", got.Entries[0])
		}
		if got.Entries[0].Assessment != review.ImpactAffected {
			t.Fatalf("assessment = %s", got.Entries[0].Assessment)
		}
	})

	t.Run("parent_current_next_at_focus", func(t *testing.T) {
		got, err := svc.GetView(ctx, presentation.ViewQuery{
			SessionID: "sess-1", Lens: "behavior", FocusID: "beh-1",
		})
		if err != nil {
			t.Fatal(err)
		}
		if got.Current == nil || got.Current.ID != "beh-1" {
			t.Fatalf("current = %+v", got.Current)
		}
		if got.Parent == nil || got.Parent.ID != "chg-1" {
			t.Fatalf("parent = %+v", got.Parent)
		}
		if len(got.Next) != 1 || got.Next[0].ID != "ev-1" {
			t.Fatalf("next = %+v", got.Next)
		}
	})

	t.Run("allowed_actions_from_engine_source", func(t *testing.T) {
		got, err := svc.GetView(ctx, presentation.ViewQuery{SessionID: "sess-1", Lens: "behavior"})
		if err != nil {
			t.Fatal(err)
		}
		want := []string{"record_decision", "record_visit", "record_feedback"}
		if !reflect.DeepEqual(got.AllowedActions, want) {
			t.Fatalf("actions = %+v", got.AllowedActions)
		}
	})

	t.Run("projection_omits_coverage", func(t *testing.T) {
		got, err := svc.GetView(ctx, presentation.ViewQuery{SessionID: "sess-1", Lens: "goal"})
		if err != nil {
			t.Fatal(err)
		}
		v := reflect.ValueOf(got)
		for i := 0; i < v.NumField(); i++ {
			name := v.Type().Field(i).Name
			if strings.Contains(strings.ToLower(name), "coverage") {
				t.Fatalf("ReviewView must not expose coverage fields, found %s", name)
			}
		}
	})

	t.Run("stable_cursor_paging", func(t *testing.T) {
		page1, err := svc.GetView(ctx, presentation.ViewQuery{
			SessionID: "sess-1", Lens: "behavior", Limit: 1,
		})
		if err != nil {
			t.Fatal(err)
		}
		if !page1.HasMore || page1.NextCursor == "" || len(page1.Entries) != 1 || page1.Entries[0].Node.ID != "beh-1" {
			t.Fatalf("page1 = %+v", page1)
		}
		page2, err := svc.GetView(ctx, presentation.ViewQuery{
			SessionID: "sess-1", Lens: "behavior", Limit: 1, Cursor: page1.NextCursor,
		})
		if err != nil {
			t.Fatal(err)
		}
		if page2.HasMore || len(page2.Entries) != 1 || page2.Entries[0].Node.ID != "beh-2" {
			t.Fatalf("page2 = %+v", page2)
		}
		_, err = svc.GetView(ctx, presentation.ViewQuery{
			SessionID: "sess-1", Lens: "behavior", Cursor: "v99|behavior|0",
		})
		if !errors.Is(err, presentation.ErrInvalidCursor) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("unknown_lens", func(t *testing.T) {
		_, err := svc.GetView(ctx, presentation.ViewQuery{SessionID: "sess-1", Lens: "nope"})
		if !errors.Is(err, presentation.ErrUnknownLens) {
			t.Fatalf("err = %v", err)
		}
	})
}
