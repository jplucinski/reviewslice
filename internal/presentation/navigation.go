package presentation

import (
	"fmt"

	"github.com/jedrz/changegraph/internal/review"
)

// NavigationKind selects a pure navigation step.
type NavigationKind string

const (
	// NavEnter follows one edge to a node. A node already on the graph path becomes a cycle link.
	NavEnter NavigationKind = "enter"
	// NavBack restores the previous visit, including that lens position.
	NavBack NavigationKind = "back"
	// NavRestore reapplies the saved position of a lens without popping history.
	NavRestore NavigationKind = "restore"
	// NavScroll changes the scroll offset and leaves the graph path in place.
	NavScroll NavigationKind = "scroll"
	// NavLens moves to another lens and remembers the position being left.
	NavLens NavigationKind = "lens"
)

// HistoryEntry is one visit. It is not a step of the graph path.
type HistoryEntry struct {
	Lens      string
	GraphPath []review.NodeID
	Focus     review.NodeID
	Scroll    int
}

// CycleLink points at a node already present on the graph path.
type CycleLink struct {
	From review.NodeID
	To   review.NodeID
}

// NavigationState is the shared position for later terminals and APIs.
// GraphPath follows edges. History and LensMemory are separate.
type NavigationState struct {
	Lens       string
	Graph      review.Graph
	GraphPath  []review.NodeID
	History    []HistoryEntry
	Focus      review.NodeID
	Scroll     int
	Cycle      *CycleLink
	LensMemory map[string]HistoryEntry
}

// NavigationCommand is one pure navigation request.
type NavigationCommand struct {
	Kind   NavigationKind
	NodeID review.NodeID
	Lens   string
	Scroll int
}

// Navigate applies cmd to a copy of state. It does not read or write a repository.
func Navigate(state NavigationState, cmd NavigationCommand) (NavigationState, error) {
	switch cmd.Kind {
	case NavScroll:
		return navScroll(state, cmd)
	case NavEnter:
		return navEnter(state, cmd)
	case NavBack:
		return navBack(state)
	case NavLens:
		return navLens(state, cmd)
	case NavRestore:
		return navRestore(state, cmd)
	default:
		return NavigationState{}, fmt.Errorf("unknown navigation command %q", cmd.Kind)
	}
}

func navScroll(state NavigationState, cmd NavigationCommand) (NavigationState, error) {
	if cmd.Scroll < 0 {
		return NavigationState{}, fmt.Errorf("scroll %d", cmd.Scroll)
	}
	next := copyState(state)
	next.Scroll = cmd.Scroll
	return next, nil
}

func navEnter(state NavigationState, cmd NavigationCommand) (NavigationState, error) {
	node, ok := graphNode(state.Graph, cmd.NodeID)
	if !ok {
		return NavigationState{}, fmt.Errorf("unknown node %s", cmd.NodeID)
	}
	if !hasEdge(state.Graph, state.Focus, node.ID) {
		return NavigationState{}, fmt.Errorf("no edge from %s to %s", state.Focus, node.ID)
	}
	next := copyState(state)
	next.History = append(next.History, positionOf(state))
	if pathContains(state.GraphPath, node.ID) {
		next.Cycle = &CycleLink{From: state.Focus, To: node.ID}
		return next, nil
	}
	next.Cycle = nil
	next.GraphPath = append(cloneIDs(state.GraphPath), node.ID)
	next.Focus = node.ID
	next.Scroll = 0
	return next, nil
}

func navBack(state NavigationState) (NavigationState, error) {
	if len(state.History) == 0 {
		return NavigationState{}, fmt.Errorf("no navigation history")
	}
	prev := state.History[len(state.History)-1]
	next := copyState(state)
	next.History = cloneHistory(state.History[:len(state.History)-1])
	next.Lens = prev.Lens
	next.GraphPath = cloneIDs(prev.GraphPath)
	next.Focus = prev.Focus
	next.Scroll = prev.Scroll
	next.Cycle = nil
	return next, nil
}

func navLens(state NavigationState, cmd NavigationCommand) (NavigationState, error) {
	if cmd.Lens == "" {
		return NavigationState{}, fmt.Errorf("lens is required")
	}
	node, ok := graphNode(state.Graph, cmd.NodeID)
	if !ok {
		return NavigationState{}, fmt.Errorf("unknown node %s", cmd.NodeID)
	}
	next := copyState(state)
	if next.LensMemory == nil {
		next.LensMemory = map[string]HistoryEntry{}
	}
	saved := positionOf(state)
	next.LensMemory[state.Lens] = saved
	next.History = append(next.History, positionOf(state))
	next.Lens = cmd.Lens
	next.GraphPath = []review.NodeID{node.ID}
	next.Focus = node.ID
	next.Scroll = 0
	next.Cycle = nil
	return next, nil
}

func navRestore(state NavigationState, cmd NavigationCommand) (NavigationState, error) {
	lens := cmd.Lens
	if lens == "" {
		lens = state.Lens
	}
	saved, ok := state.LensMemory[lens]
	if !ok {
		return NavigationState{}, fmt.Errorf("no saved position for lens %s", lens)
	}
	next := copyState(state)
	next.Lens = saved.Lens
	if next.Lens == "" {
		next.Lens = lens
	}
	next.GraphPath = cloneIDs(saved.GraphPath)
	next.Focus = saved.Focus
	next.Scroll = saved.Scroll
	next.Cycle = nil
	return next, nil
}

func copyState(state NavigationState) NavigationState {
	next := state
	next.GraphPath = cloneIDs(state.GraphPath)
	next.History = cloneHistory(state.History)
	next.LensMemory = cloneMemory(state.LensMemory)
	if state.Cycle != nil {
		link := *state.Cycle
		next.Cycle = &link
	}
	return next
}

func positionOf(state NavigationState) HistoryEntry {
	return HistoryEntry{
		Lens:      state.Lens,
		GraphPath: cloneIDs(state.GraphPath),
		Focus:     state.Focus,
		Scroll:    state.Scroll,
	}
}

func cloneIDs(ids []review.NodeID) []review.NodeID {
	if ids == nil {
		return nil
	}
	return append([]review.NodeID(nil), ids...)
}

func cloneHistory(entries []HistoryEntry) []HistoryEntry {
	if entries == nil {
		return nil
	}
	out := make([]HistoryEntry, len(entries))
	for i, entry := range entries {
		entry.GraphPath = cloneIDs(entry.GraphPath)
		out[i] = entry
	}
	return out
}

func cloneMemory(memory map[string]HistoryEntry) map[string]HistoryEntry {
	if memory == nil {
		return nil
	}
	out := make(map[string]HistoryEntry, len(memory))
	for lens, entry := range memory {
		entry.GraphPath = cloneIDs(entry.GraphPath)
		out[lens] = entry
	}
	return out
}

func graphNode(g review.Graph, id review.NodeID) (review.Node, bool) {
	for _, node := range g.Nodes {
		if node.ID == id {
			return node, true
		}
	}
	return review.Node{}, false
}

func hasEdge(g review.Graph, from, to review.NodeID) bool {
	for _, edge := range g.Edges {
		if edge.FromID == from && edge.ToID == to {
			return true
		}
	}
	return false
}

func pathContains(path []review.NodeID, id review.NodeID) bool {
	for _, cur := range path {
		if cur == id {
			return true
		}
	}
	return false
}
