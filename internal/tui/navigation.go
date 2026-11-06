package tui

import (
	"context"
	"strconv"

	tea "charm.land/bubbletea/v2"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/presentation"
	"github.com/jedrz/changegraph/internal/review"
)

// VisitRecorder is the local API call a drill-down uses. It records visited, never reviewed.
type VisitRecorder interface {
	RecordVisit(ctx context.Context, cmd engine.VisitCommand) error
}

// Navigator maps list and history keys onto presentation.Navigate.
type Navigator struct {
	state     presentation.NavigationState
	visits    VisitRecorder
	session   engine.SessionID
	selection int
	panel     int
	width     int
	height    int
	notice    string
	redo      []navPlace
}

type navPlace struct {
	state     presentation.NavigationState
	selection int
	panel     int
}

var navPanels = []string{"categories", "column", "details"}

// NewNavigator starts at the supplied position. Page moves use two rows until a resize.
func NewNavigator(state presentation.NavigationState, visits VisitRecorder, session engine.SessionID) Navigator {
	return Navigator{state: state, visits: visits, session: session}
}

// Update applies one terminal message. Navigation does not record a decision.
func (n Navigator) Update(msg tea.Msg) (Navigator, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		if msg.Width > 0 {
			n.width = msg.Width
		}
		if msg.Height > 0 {
			n.height = msg.Height
		}
		return n, nil
	case tea.KeyPressMsg:
		return n.onKey(msg)
	default:
		return n, nil
	}
}

// JumpShared moves to a lens for a node already on the graph path.
// The history stack and the path stay as they are.
func (n Navigator) JumpShared(lens string, id review.NodeID) (Navigator, error) {
	if lens == "" || id == "" {
		return n, errString("lens and node are required")
	}
	if !pathHas(n.state.GraphPath, id) {
		return n, errString("node " + string(id) + " is not on the path")
	}
	n.state.Lens = lens
	n.notice = ""
	return n, nil
}

// State is the navigation position after the last key.
func (n Navigator) State() presentation.NavigationState { return n.state }

// Selection is the highlighted child of the focused node.
func (n Navigator) Selection() int { return n.selection }

// Panel is the focused panel name.
func (n Navigator) Panel() string {
	if n.panel < 0 || n.panel >= len(navPanels) {
		return navPanels[0]
	}
	return navPanels[n.panel]
}

// Notice is the status for a boundary or a missing binding.
func (n Navigator) Notice() string { return n.notice }

func (n Navigator) onKey(k tea.KeyPressMsg) (Navigator, tea.Cmd) {
	action, consumed := ResolveAction(k, ScopeList, ActionAvailability{})
	if !consumed {
		n.notice = "no binding"
		return n, nil
	}
	switch action {
	case ActionListPrevious:
		return n.move(-1), nil
	case ActionListNext:
		return n.move(1), nil
	case ActionListFirst:
		return n.moveTo(0), nil
	case ActionListLast:
		return n.moveTo(len(n.children()) - 1), nil
	case ActionListPageUp:
		return n.move(-n.page()), nil
	case ActionListPageDown:
		return n.move(n.page()), nil
	case ActionNavigationOpen:
		return n.enter()
	case ActionNavigationParent, ActionHistoryBack:
		return n.back(), nil
	case ActionHistoryForward:
		return n.forward(), nil
	case ActionFocusNext:
		return n.shiftPanel(1), nil
	case ActionFocusPrevious:
		return n.shiftPanel(-1), nil
	default:
		n.notice = "no binding"
		return n, nil
	}
}

func (n Navigator) move(delta int) Navigator {
	kids := n.children()
	if len(kids) == 0 {
		n.notice = "nothing further to open"
		return n
	}
	next := n.selection + delta
	if next < 0 {
		n.notice = "already at the top"
		return n
	}
	if next >= len(kids) {
		n.notice = "already at the bottom"
		return n
	}
	n.selection = next
	n.notice = ""
	return n.syncScroll()
}

func (n Navigator) moveTo(index int) Navigator {
	kids := n.children()
	if len(kids) == 0 {
		n.notice = "nothing further to open"
		return n
	}
	if index < 0 {
		index = 0
	}
	if index >= len(kids) {
		index = len(kids) - 1
	}
	n.selection = index
	n.notice = ""
	return n.syncScroll()
}

func (n Navigator) enter() (Navigator, tea.Cmd) {
	kids := n.children()
	if n.selection < 0 || n.selection >= len(kids) {
		n.notice = "nothing further to open"
		return n, nil
	}
	target := kids[n.selection]
	scrolled, err := presentation.Navigate(n.state, presentation.NavigationCommand{
		Kind:   presentation.NavScroll,
		Scroll: n.selection,
	})
	if err != nil {
		n.notice = err.Error()
		return n, nil
	}
	entered, err := presentation.Navigate(scrolled, presentation.NavigationCommand{
		Kind:   presentation.NavEnter,
		NodeID: target,
	})
	if err != nil {
		n.notice = err.Error()
		return n, nil
	}
	n.state = entered
	n.redo = nil
	if entered.Cycle == nil {
		n.selection = 0
	}
	n.notice = ""
	return n, n.visit(target)
}

func (n Navigator) back() Navigator {
	if len(n.state.History) == 0 {
		n.notice = "Poziom główny"
		return n
	}
	n.redo = append(n.redo, navPlace{state: n.state, selection: n.selection, panel: n.panel})
	next, err := presentation.Navigate(n.state, presentation.NavigationCommand{Kind: presentation.NavBack})
	if err != nil {
		n.notice = err.Error()
		return n
	}
	n.state = next
	n.selection = next.Scroll
	n.notice = ""
	return n
}

func (n Navigator) forward() Navigator {
	if len(n.redo) == 0 {
		n.notice = "no binding"
		return n
	}
	place := n.redo[len(n.redo)-1]
	n.redo = n.redo[:len(n.redo)-1]
	n.state = place.state
	n.selection = place.selection
	n.panel = place.panel
	n.notice = ""
	return n
}

func (n Navigator) shiftPanel(delta int) Navigator {
	n.panel += delta
	for n.panel < 0 {
		n.panel += len(navPanels)
	}
	n.panel %= len(navPanels)
	n.notice = ""
	return n
}

func (n Navigator) syncScroll() Navigator {
	next, err := presentation.Navigate(n.state, presentation.NavigationCommand{
		Kind:   presentation.NavScroll,
		Scroll: n.selection,
	})
	if err != nil {
		n.notice = err.Error()
		return n
	}
	n.state = next
	return n
}

func (n Navigator) visit(id review.NodeID) tea.Cmd {
	if n.visits == nil {
		return nil
	}
	cmd := engine.VisitCommand{
		CommandID:       "visit-" + string(id),
		SessionID:       n.session,
		NodeID:          id,
		Lens:            n.state.Lens,
		Depth:           strconv.Itoa(len(n.state.GraphPath)),
		Kind:            engine.VisitVisited,
		Snapshot:        n.state.Graph.Snapshot,
		ExpectedVersion: 0,
	}
	visits := n.visits
	return func() tea.Msg {
		err := visits.RecordVisit(context.Background(), cmd)
		return visitDone{err: err}
	}
}

func (n Navigator) children() []review.NodeID {
	var out []review.NodeID
	for _, edge := range n.state.Graph.Edges {
		if edge.FromID == n.state.Focus {
			out = append(out, edge.ToID)
		}
	}
	return out
}

func (n Navigator) page() int {
	if n.height > 4 {
		return n.height / 4
	}
	return 2
}

func pathHas(path []review.NodeID, id review.NodeID) bool {
	for _, cur := range path {
		if cur == id {
			return true
		}
	}
	return false
}

type visitDone struct {
	err error
}

type errString string

func (e errString) Error() string { return string(e) }
