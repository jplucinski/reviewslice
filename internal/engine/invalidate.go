package engine

import (
	"context"
	"fmt"
	"sync"

	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
)

const (
	// DecisionStale is a decision invalidated because its evidence is no longer current.
	DecisionStale = "stale"
)

// SourceChange is one path whose content hash may differ between snapshots.
type SourceChange struct {
	Path, PrevHash, NextHash string
}

// InvalidationView supplies hash and dependency facts for a snapshot change.
// A nil view is not an empty diff: those facts are unknown.
type InvalidationView interface {
	SourceChanges(ctx context.Context, prev, next review.SnapshotRef) ([]SourceChange, error)
	Dependencies(ctx context.Context, snapshot review.SnapshotRef) (source.DependencyIndex, error)
}

var invalidationViews sync.Map

// BindInvalidationView attaches the source facts used by UpdateSnapshot.
// A nil view is left unbound.
func BindInvalidationView(s *Service, view InvalidationView) {
	if s == nil || view == nil {
		return
	}
	invalidationViews.Store(s, view)
}

func invalidationViewFor(s *Service) InvalidationView {
	if s == nil {
		return nil
	}
	v, ok := invalidationViews.Load(s)
	if !ok {
		return nil
	}
	return v.(InvalidationView)
}

// UpdateSnapshot moves the session to cmd.Snapshot and marks dependent evidence
// and decisions stale. The same snapshot is a no-op. Invalidation is computed
// before SessionStore.Commit.
func (s *Service) UpdateSnapshot(ctx context.Context, cmd UpdateSnapshotCommand) (CommandResult, error) {
	store := sessionStoreFor(s)
	if store == nil {
		return CommandResult{}, ErrSessionStoreRequired
	}
	if err := ctx.Err(); err != nil {
		return CommandResult{}, err
	}
	if cmd.CommandID == "" || cmd.SessionID == "" {
		return CommandResult{}, fmt.Errorf("command and session id are required")
	}
	if cmd.Snapshot.RepoID == "" || cmd.Snapshot.BaseSHA == "" || cmd.Snapshot.HeadSHA == "" {
		return CommandResult{}, fmt.Errorf("snapshot repo and revisions are required")
	}
	current, err := store.Load(ctx, cmd.SessionID)
	if err != nil {
		return CommandResult{}, err
	}
	if current.State == "" {
		return CommandResult{}, fmt.Errorf("session not found")
	}
	if current.Snapshot == cmd.Snapshot {
		return CommandResult{CommandID: cmd.CommandID, Version: current.Version}, nil
	}

	view := invalidationViewFor(s)
	var changes []SourceChange
	var deps source.DependencyIndex
	if view != nil {
		changes, err = view.SourceChanges(ctx, current.Snapshot, cmd.Snapshot)
		if err != nil {
			return CommandResult{}, err
		}
		deps, err = view.Dependencies(ctx, cmd.Snapshot)
		if err != nil {
			return CommandResult{}, err
		}
	}

	next := invalidateAggregate(current, cmd.Snapshot, view == nil, changes, deps)
	result := CommandResult{CommandID: cmd.CommandID, Version: current.Version + 1}
	mut := Mutation{
		Session:         next,
		ExpectedVersion: current.Version,
		CommandID:       cmd.CommandID,
		PayloadHash:     payloadHashUpdateSnapshot(cmd),
		Result:          result,
	}
	got, err := store.Commit(ctx, mut)
	if err != nil {
		return CommandResult{}, err
	}
	return got, nil
}

func payloadHashUpdateSnapshot(cmd UpdateSnapshotCommand) string {
	snap := cmd.Snapshot
	return fmt.Sprintf("snapshot|%s|%s|%s|%s|%s", cmd.SessionID, snap.RepoID, snap.BaseSHA, snap.HeadSHA, snap.DirtyContentHash)
}

// invalidateAggregate copies the aggregate, then marks evidence and appends
// decisions. It does no I/O. conservative is the nil-view path: every evidence
// node is stale because hash and dependency facts are unknown.
func invalidateAggregate(current SessionAggregate, nextSnap review.SnapshotRef, conservative bool, changes []SourceChange, deps source.DependencyIndex) SessionAggregate {
	next := current
	next.Snapshot = nextSnap
	next.Graph = cloneGraph(current.Graph, nextSnap)
	next.Decisions = cloneDecisions(current.Decisions)

	staleNodes := map[review.NodeID]struct{}{}
	var paths map[string]struct{}
	if !conservative {
		paths = stalePaths(changes, deps)
	}
	for i, n := range next.Graph.Nodes {
		if n.Type != review.NodeTypeEvidence {
			continue
		}
		if !conservative && !nodeOnPaths(n, paths) {
			continue
		}
		next.Graph.Nodes[i].Subtype = string(review.OutcomeStale)
		staleNodes[n.ID] = struct{}{}
	}

	extra := staleDecisions(next.Decisions, staleNodes, next.Graph.Edges, nextSnap)
	if len(extra) > 0 {
		next.Decisions = append(next.Decisions, extra...)
	}
	return next
}

func staleDecisions(decisions []DecisionRecord, staleNodes map[review.NodeID]struct{}, edges []review.Edge, nextSnap review.SnapshotRef) []DecisionRecord {
	var extra []DecisionRecord
	for _, d := range decisions {
		if !decisionDepends(d.NodeID, staleNodes, edges) {
			continue
		}
		extra = append(extra, DecisionRecord{
			NodeID:        d.NodeID,
			Status:        DecisionStale,
			Actor:         d.Actor,
			Reason:        "invalidated",
			Snapshot:      nextSnap,
			ObligationIDs: cloneObligations(d.ObligationIDs),
		})
	}
	return extra
}

func decisionDepends(id review.NodeID, staleNodes map[review.NodeID]struct{}, edges []review.Edge) bool {
	if _, ok := staleNodes[id]; ok {
		return true
	}
	for _, e := range edges {
		if e.FromID == id {
			if _, ok := staleNodes[e.ToID]; ok {
				return true
			}
		}
		if e.ToID == id {
			if _, ok := staleNodes[e.FromID]; ok {
				return true
			}
		}
	}
	return false
}

func stalePaths(changes []SourceChange, deps source.DependencyIndex) map[string]struct{} {
	changed := map[string]struct{}{}
	for _, c := range changes {
		if c.PrevHash != c.NextHash {
			changed[c.Path] = struct{}{}
		}
	}
	uncertain := map[string]struct{}{}
	for _, cand := range deps.Unresolved {
		if cand.Certainty != source.CertaintyUnknown {
			continue
		}
		for _, ref := range cand.SourceRefs {
			uncertain[ref.Path] = struct{}{}
		}
	}
	stale := map[string]struct{}{}
	for path := range changed {
		stale[path] = struct{}{}
	}
	for _, dep := range deps.Edges {
		if dep.Kind != "rename" && dep.Kind != "cross" {
			continue
		}
		from, to := dep.From.Path, dep.To.Path
		_, fromUncertain := uncertain[from]
		_, toUncertain := uncertain[to]
		if !fromUncertain && !toUncertain {
			continue
		}
		stale[from] = struct{}{}
		stale[to] = struct{}{}
	}
	return stale
}

func nodeOnPaths(n review.Node, paths map[string]struct{}) bool {
	if n.Before != nil {
		if _, ok := paths[n.Before.Path]; ok {
			return true
		}
	}
	if n.After != nil {
		if _, ok := paths[n.After.Path]; ok {
			return true
		}
	}
	for _, ref := range n.SourceRefs {
		if _, ok := paths[ref.Path]; ok {
			return true
		}
	}
	return false
}

func cloneGraph(g review.Graph, snap review.SnapshotRef) review.Graph {
	out := g
	out.Snapshot = snap
	out.Nodes = cloneNodes(g.Nodes)
	out.Edges = cloneEdges(g.Edges)
	out.Assessments = cloneAssessments(g.Assessments)
	return out
}

func cloneNodes(in []review.Node) []review.Node {
	if in == nil {
		return nil
	}
	out := make([]review.Node, len(in))
	for i, n := range in {
		out[i] = n
		out[i].SourceRefs = cloneSourceRefs(n.SourceRefs)
		if n.Before != nil {
			before := *n.Before
			out[i].Before = &before
		}
		if n.After != nil {
			after := *n.After
			out[i].After = &after
		}
	}
	return out
}

func cloneEdges(in []review.Edge) []review.Edge {
	if in == nil {
		return nil
	}
	out := make([]review.Edge, len(in))
	copy(out, in)
	return out
}

func cloneAssessments(in []review.Assessment) []review.Assessment {
	if in == nil {
		return nil
	}
	out := make([]review.Assessment, len(in))
	for i, a := range in {
		out[i] = a
		out[i].SourceRefs = cloneSourceRefs(a.SourceRefs)
	}
	return out
}

func cloneSourceRefs(in []review.SourceRef) []review.SourceRef {
	if in == nil {
		return nil
	}
	out := make([]review.SourceRef, len(in))
	copy(out, in)
	return out
}

func cloneDecisions(in []DecisionRecord) []DecisionRecord {
	if in == nil {
		return nil
	}
	out := make([]DecisionRecord, len(in))
	for i, d := range in {
		out[i] = d
		out[i].ObligationIDs = cloneObligations(d.ObligationIDs)
	}
	return out
}

func cloneObligations(in []review.RequirementID) []review.RequirementID {
	if in == nil {
		return nil
	}
	out := make([]review.RequirementID, len(in))
	copy(out, in)
	return out
}
