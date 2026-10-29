// Package presentation projects review graphs into shared UI view models (T36).
package presentation

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
)

const (
	defaultPageSize = 50
	maxPageSize     = 100
)

// ErrSessionNotFound means the view source has no matching session.
var ErrSessionNotFound = errors.New("session not found")

// ErrUnknownLens means the query lens is not supported by projections.
var ErrUnknownLens = errors.New("unknown lens")

// ErrInvalidCursor means the paging cursor does not match the current graph version or lens.
var ErrInvalidCursor = errors.New("invalid cursor")

// ViewSource loads session state and engine-owned command affordances.
type ViewSource interface {
	LoadAggregate(ctx context.Context, id engine.SessionID) (engine.SessionAggregate, error)
	AllowedActions(ctx context.Context, agg engine.SessionAggregate) ([]string, error)
}

// ViewQuery selects a lens projection and optional focus for parent/current/next navigation.
type ViewQuery struct {
	SessionID engine.SessionID
	Lens      string
	FocusID   review.NodeID
	Cursor    string
	Limit     int
}

// ViewNodeRef identifies one node in a projection without duplicating graph storage.
type ViewNodeRef struct {
	ID    review.NodeID
	Type  review.NodeType
	Title string
}

// ViewEntry is one row in a paged lens listing with assessment epistemics preserved.
type ViewEntry struct {
	Node       ViewNodeRef
	Assessment review.ImpactStatus
	Provenance review.ProvenanceStatus
}

// ReviewView is the shared read model for CLI, TUI, and agent clients.
// Coverage is owned by engine.GetCoverage; it is intentionally absent here.
type ReviewView struct {
	SessionID      engine.SessionID
	GraphVersion   engine.Version
	Snapshot       review.SnapshotRef
	Lens           string
	Roots          []ViewNodeRef
	Parent         *ViewNodeRef
	Current        *ViewNodeRef
	Next           []ViewNodeRef
	Entries        []ViewEntry
	NextCursor     string
	HasMore        bool
	AllowedActions []string
}

// Service builds ReviewView projections from engine session state.
type Service struct {
	src ViewSource
}

// New binds a view source. The source must supply allowed actions from engine policy.
func New(src ViewSource) *Service {
	return &Service{src: src}
}

// GetView returns a lens projection with stable paging and navigation anchors.
func (s *Service) GetView(ctx context.Context, query ViewQuery) (ReviewView, error) {
	if s == nil || s.src == nil {
		return ReviewView{}, fmt.Errorf("view source is required")
	}
	if err := ctx.Err(); err != nil {
		return ReviewView{}, err
	}
	if query.SessionID == "" {
		return ReviewView{}, fmt.Errorf("session id is required")
	}
	dim, ok := lensDimension(query.Lens)
	if !ok {
		return ReviewView{}, ErrUnknownLens
	}

	agg, err := s.src.LoadAggregate(ctx, query.SessionID)
	if err != nil {
		return ReviewView{}, err
	}
	if agg.ID == "" {
		return ReviewView{}, ErrSessionNotFound
	}

	actions, err := s.src.AllowedActions(ctx, agg)
	if err != nil {
		return ReviewView{}, err
	}

	limit := query.Limit
	if limit <= 0 {
		limit = defaultPageSize
	}
	if limit > maxPageSize {
		limit = maxPageSize
	}

	index := indexGraph(agg.Graph)
	roots := rootsForLens(agg.Graph, query.Lens, index)
	rootRefs := refsFromIDs(agg.Graph, roots)

	start, err := decodeCursor(query.Cursor, agg.Version, query.Lens, len(roots))
	if err != nil {
		return ReviewView{}, err
	}
	end := start + limit
	hasMore := end < len(roots)
	if end > len(roots) {
		end = len(roots)
	}

	entries := make([]ViewEntry, 0, end-start)
	for _, id := range roots[start:end] {
		n, ok := index[id]
		if !ok {
			continue
		}
		entries = append(entries, ViewEntry{
			Node:       nodeRef(n),
			Assessment: assessmentForDimension(agg.Graph, dim),
			Provenance: n.Provenance.Status,
		})
	}

	var nextCursor string
	if hasMore {
		nextCursor = encodeCursor(agg.Version, query.Lens, end)
	}

	out := ReviewView{
		SessionID:      agg.ID,
		GraphVersion:   agg.Version,
		Snapshot:       agg.Snapshot,
		Lens:           query.Lens,
		Roots:          rootRefs,
		Entries:        entries,
		NextCursor:     nextCursor,
		HasMore:        hasMore,
		AllowedActions: append([]string(nil), actions...),
	}

	if query.FocusID != "" {
		parentID, nextIDs := navigationForFocus(agg.Graph, query.FocusID, index)
		if n, ok := index[query.FocusID]; ok {
			cur := nodeRef(n)
			out.Current = &cur
		}
		if parentID != "" {
			if n, ok := index[parentID]; ok {
				p := nodeRef(n)
				out.Parent = &p
			}
		}
		out.Next = refsFromIDs(agg.Graph, nextIDs)
	}

	return out, nil
}

func lensDimension(lens string) (review.AssessmentDimension, bool) {
	switch strings.ToLower(lens) {
	case "goal", "intent":
		return review.DimBehavior, true // goal lens still surfaces behavior assessment on change roots
	case "behavior":
		return review.DimBehavior, true
	case "architecture":
		return review.DimArchitecture, true
	case "data":
		return review.DimData, true
	case "contracts":
		return review.DimContracts, true
	case "integrations":
		return review.DimIntegrations, true
	case "runtime", "evidence", "source", "implementation":
		return review.DimRuntime, true
	default:
		return "", false
	}
}

func indexGraph(g review.Graph) map[review.NodeID]review.Node {
	out := make(map[review.NodeID]review.Node, len(g.Nodes))
	for _, n := range g.Nodes {
		out[n.ID] = n
	}
	return out
}

func rootsForLens(g review.Graph, lens string, index map[review.NodeID]review.Node) []review.NodeID {
	child := childTargets(g.Edges)
	var ids []review.NodeID
	switch strings.ToLower(lens) {
	case "goal", "intent":
		for _, n := range g.Nodes {
			if n.Type == review.NodeTypeChange || n.Type == review.NodeTypeIntent {
				ids = append(ids, n.ID)
			}
		}
	case "behavior":
		for _, n := range g.Nodes {
			if n.Type == review.NodeTypeBehavior {
				ids = append(ids, n.ID)
			}
		}
	case "architecture":
		for _, n := range g.Nodes {
			if n.Type == review.NodeTypeArchitecture {
				ids = append(ids, n.ID)
			}
		}
	default:
		for id := range index {
			if _, hasParent := child[id]; !hasParent {
				ids = append(ids, id)
			}
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

func childTargets(edges []review.Edge) map[review.NodeID]struct{} {
	out := make(map[review.NodeID]struct{})
	for _, e := range edges {
		out[e.ToID] = struct{}{}
	}
	return out
}

func navigationForFocus(g review.Graph, focus review.NodeID, index map[review.NodeID]review.Node) (parent review.NodeID, next []review.NodeID) {
	for _, e := range g.Edges {
		if e.ToID == focus {
			parent = e.FromID
		}
		if e.FromID == focus {
			next = append(next, e.ToID)
		}
	}
	sort.Slice(next, func(i, j int) bool { return next[i] < next[j] })
	return parent, next
}

func refsFromIDs(g review.Graph, ids []review.NodeID) []ViewNodeRef {
	index := indexGraph(g)
	out := make([]ViewNodeRef, 0, len(ids))
	for _, id := range ids {
		if n, ok := index[id]; ok {
			out = append(out, nodeRef(n))
		}
	}
	return out
}

func nodeRef(n review.Node) ViewNodeRef {
	return ViewNodeRef{ID: n.ID, Type: n.Type, Title: n.Title}
}

func assessmentForDimension(g review.Graph, dim review.AssessmentDimension) review.ImpactStatus {
	for _, a := range g.Assessments {
		if a.Dimension == dim {
			return a.Status
		}
	}
	return review.ImpactUnknown
}

func encodeCursor(version engine.Version, lens string, offset int) string {
	return fmt.Sprintf("v%d|%s|%d", version, lens, offset)
}

func decodeCursor(cursor string, version engine.Version, lens string, max int) (int, error) {
	if cursor == "" {
		return 0, nil
	}
	parts := strings.Split(cursor, "|")
	if len(parts) != 3 || parts[0] != fmt.Sprintf("v%d", version) || parts[1] != lens {
		return 0, ErrInvalidCursor
	}
	off, err := strconv.Atoi(parts[2])
	if err != nil || off < 0 || off > max {
		return 0, ErrInvalidCursor
	}
	return off, nil
}
