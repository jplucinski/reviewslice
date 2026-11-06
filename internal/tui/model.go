package tui

import (
	"context"
	"fmt"
	"strings"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/presentation"
	"github.com/jedrz/changegraph/internal/review"
)

const (
	idCategories  = "categories"
	idParent      = "parent"
	pageLimit     = 50
	minPanelWidth = 28
	defaultWidth  = 120
	defaultHeight = 32
)

// Root categories are the lenses the left list can open.
var rootCategories = []string{
	"goal",
	"behavior",
	"architecture",
	"data",
	"contracts",
	"integrations",
	"runtime",
}

// ViewClient loads one shared review view. The TUI does not open the engine or a database.
type ViewClient interface {
	GetView(ctx context.Context, query presentation.ViewQuery) (presentation.ReviewView, error)
}

type fetchKind int

const (
	fetchRoots fetchKind = iota
	fetchMore
	fetchChildren
)

type row struct {
	id         review.NodeID
	title      string
	provenance string
	assessment string
}

type column struct {
	id       string
	name     string
	rows     []row
	selected int
	scroll   int
	partial  bool
}

type viewMsg struct {
	seq   int
	kind  fetchKind
	depth int
	lens  string
	view  presentation.ReviewView
	err   error
}

// Model is the Bubble Tea v2 screen for root categories and flat columns.
type Model struct {
	client       ViewClient
	sessionID    engine.SessionID
	catIndex     int
	catScroll    int
	levels       []column
	parent       *column
	logicalFocus string
	inputScope   InputScope
	evidenceMode string
	helpOpen     bool
	helpScope    InputScope
	quitGuard    func() bool
	graphVersion engine.Version
	width        int
	height       int
	notice       string
	seq          int
	cancel       context.CancelFunc
	vp           viewport.Model
}

// New starts at the category list for one session.
func New(sessionID engine.SessionID, client ViewClient) Model {
	vp := viewport.New(viewport.WithWidth(24), viewport.WithHeight(8))
	vp.KeyMap = viewport.KeyMap{}
	vp.MouseWheelEnabled = false
	vp.SoftWrap = false
	m := Model{
		client:       client,
		sessionID:    sessionID,
		logicalFocus: idCategories,
		width:        defaultWidth,
		height:       defaultHeight,
		vp:           vp,
	}
	return m.sync()
}

// Init does not fetch. A column appears after the user opens a category.
func (m Model) Init() tea.Cmd { return nil }

// Update owns selection, focus, path, and scroll.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		if msg.Width > 0 {
			m.width = msg.Width
		}
		if msg.Height > 0 {
			m.height = msg.Height
		}
		return m.sync(), nil
	case viewMsg:
		next, cmd := m.apply(msg)
		return next.sync(), cmd
	case tea.PasteMsg, tea.PasteStartMsg, tea.PasteEndMsg:
		return m, nil
	case tea.KeyReleaseMsg:
		return m, nil
	case tea.KeyPressMsg:
		next, cmd := m.onKey(msg)
		return next.sync(), cmd
	default:
		return m, nil
	}
}

// View renders the focused frame and the columns from model state.
func (m Model) View() tea.View {
	panels, focus, contentWidth := m.layout()
	boxes := make([]string, 0, len(panels))
	for _, p := range panels {
		focused := p.id == focus
		body := formatColumn(p)
		if focused {
			body = m.vp.View()
		}
		boxes = append(boxes, frame(p, focused, contentWidth, body))
	}
	main := lipgloss.JoinHorizontal(lipgloss.Top, boxes...)
	status := fmt.Sprintf("focus:%s graph:%d session:%s", panelName(focus, panels), int64(m.graphVersion), m.sessionID)
	if m.notice != "" {
		status += " | " + m.notice
	}
	parts := []string{main, status, CommandBarText(false)}
	if m.helpOpen {
		scope := m.helpScope
		if scope == "" {
			scope = ScopeList
		}
		parts = append(parts, HelpText(scope, m.availability(), false))
	}
	return tea.NewView(lipgloss.JoinVertical(lipgloss.Left, parts...))
}

// WithInputScope selects the panel scope used when no modal or text field is active.
func (m Model) WithInputScope(scope InputScope) Model {
	m.inputScope = scope
	return m
}

func (m Model) onKey(k tea.KeyPressMsg) (Model, tea.Cmd) {
	panel := m.inputScope
	if panel == "" {
		panel = ScopeList
	}
	ctx := KeyContext{Panel: panel}
	if m.helpOpen {
		ctx.Modal = ScopeHelp
	}
	action, consumed := DispatchAction(k, ctx, m.availability())
	if !consumed || action == "" {
		m.notice = "no binding"
		return m, nil
	}
	if reason, blocked := m.availability().Reason(action); blocked {
		m.notice = reason
		return m, nil
	}
	switch action {
	case ActionQuit:
		cmd := GuardedQuit(m.quitGuard)
		if cmd == nil {
			m.notice = "quit held"
			return m, nil
		}
		if m.cancel != nil {
			m.cancel()
		}
		return m, cmd
	case ActionListPrevious:
		return m.moveSelection(-1), nil
	case ActionListNext:
		return m.moveSelection(1), nil
	case ActionListFirst:
		return m.moveSelectionTo(0), nil
	case ActionListLast:
		return m.moveSelectionTo(1 << 30), nil
	case ActionListPageUp:
		return m.moveSelection(-(m.pageSize())), nil
	case ActionListPageDown:
		return m.moveSelection(m.pageSize()), nil
	case ActionFocusNext:
		return m.moveFocus(1), nil
	case ActionFocusPrevious:
		return m.moveFocus(-1), nil
	case ActionNavigationParent:
		return m.back(), nil
	case ActionNavigationOpen:
		return m.descend()
	case ActionNavigationDismiss:
		m.notice = ""
		return m, nil
	case ActionHelpOpen:
		m.helpOpen = true
		m.helpScope = panel
		m.notice = ""
		return m, nil
	case ActionHelpClose:
		m.helpOpen = false
		m.notice = ""
		return m, nil
	case ActionPaletteOpen:
		m.notice = string(ActionPaletteOpen)
		return m, nil
	case ActionViewportLineUp:
		m.vp.ScrollUp(1)
		return m, nil
	case ActionViewportLineDown:
		m.vp.ScrollDown(1)
		return m, nil
	case ActionViewportLeft:
		m.vp.ScrollLeft(4)
		return m, nil
	case ActionViewportRight:
		m.vp.ScrollRight(4)
		return m, nil
	case ActionViewportPageUp:
		m.vp.ScrollUp(viewportPage(m.vp.Height()))
		return m, nil
	case ActionViewportPageDown:
		m.vp.ScrollDown(viewportPage(m.vp.Height()))
		return m, nil
	case ActionViewportTop:
		m.vp.GotoTop()
		return m, nil
	case ActionViewportBottom:
		m.vp.GotoBottom()
		return m, nil
	case ActionEvidenceModeNext:
		m.evidenceMode = nextEvidenceMode(m.evidenceMode)
		m.notice = m.evidenceMode
		return m, nil
	case ActionEvidenceReturn:
		m.inputScope = ScopeList
		return m, nil
	default:
		m.notice = "no binding"
		return m, nil
	}
}

func viewportPage(height int) int {
	if height <= 1 {
		return 1
	}
	return height - 1
}

func nextEvidenceMode(cur string) string {
	switch cur {
	case "", "BASE":
		return "HEAD"
	case "HEAD":
		return "DIFF"
	default:
		return "BASE"
	}
}

func (m Model) availability() ActionAvailability {
	return ActionAvailability{}
}

func (m Model) pageSize() int {
	page := m.height / 4
	if page < 1 {
		return 1
	}
	return page
}

func (m Model) moveSelectionTo(index int) Model {
	_, focus, _ := m.layout()
	switch focus {
	case idCategories:
		if len(rootCategories) == 0 {
			m.notice = "nothing further to open"
			return m
		}
		if index < 0 {
			index = 0
		}
		if index >= len(rootCategories) {
			index = len(rootCategories) - 1
		}
		m.catIndex = index
		m.catScroll = 0
		m.notice = ""
		return m
	case idParent:
		m.notice = "already at the top"
		return m
	default:
		col := m.columnPtr(focus)
		if col == nil || len(col.rows) == 0 {
			m.notice = "no binding"
			return m
		}
		if index < 0 {
			index = 0
		}
		if index >= len(col.rows) {
			index = len(col.rows) - 1
		}
		col.selected = index
		col.scroll = 0
		m.notice = ""
		return m
	}
}

func (m Model) moveFocus(delta int) Model {
	panels, _, _ := m.layout()
	if len(panels) == 0 {
		m.notice = "no binding"
		return m
	}
	current := shownID(m.logicalFocus, panels)
	idx := 0
	for i, p := range panels {
		if p.id == current {
			idx = i
			break
		}
	}
	idx += delta
	if idx < 0 {
		idx = len(panels) - 1
	}
	if idx >= len(panels) {
		idx = 0
	}
	m.logicalFocus = panels[idx].id
	m.notice = ""
	return m
}

func (m Model) moveSelection(delta int) Model {
	_, focus, _ := m.layout()
	switch focus {
	case idCategories:
		next, notice, ok := stepIndex(m.catIndex, len(rootCategories), delta)
		if !ok {
			m.notice = notice
			return m
		}
		m.catIndex = next
		m.catScroll = 0
		m.notice = ""
		return m
	case idParent:
		if delta < 0 {
			m.notice = "already at the top"
		} else {
			m.notice = "already at the bottom"
		}
		return m
	default:
		index := -1
		for i := range m.levels {
			if m.levels[i].id == focus {
				index = i
				break
			}
		}
		if index < 0 {
			m.notice = "no binding"
			return m
		}
		next, notice, ok := stepIndex(m.levels[index].selected, len(m.levels[index].rows), delta)
		if !ok {
			m.notice = notice
			return m
		}
		m.levels[index].selected = next
		m.levels[index].scroll = 0
		m.notice = ""
		return m
	}
}

func stepIndex(current, n, delta int) (next int, notice string, ok bool) {
	if n == 0 {
		return current, "nothing further to open", false
	}
	next = current + delta
	if next < 0 {
		return current, "already at the top", false
	}
	if next >= n {
		return current, "already at the bottom", false
	}
	return next, "", true
}

func (m Model) back() Model {
	if len(m.levels) > 1 {
		m.levels = m.levels[:len(m.levels)-1]
		m.relabel()
		m.parent = nil
		m.logicalFocus = m.levels[len(m.levels)-1].id
		m.notice = ""
		return m
	}
	if m.logicalFocus != idCategories {
		m.logicalFocus = idCategories
		m.notice = ""
		return m
	}
	m.notice = "already at categories"
	return m
}

func (m Model) descend() (Model, tea.Cmd) {
	_, focus, _ := m.layout()
	switch focus {
	case idCategories:
		if len(rootCategories) == 0 || m.catIndex < 0 || m.catIndex >= len(rootCategories) {
			m.notice = "nothing further to open"
			return m, nil
		}
		lens := rootCategories[m.catIndex]
		return m.fetch(presentation.ViewQuery{
			SessionID: m.sessionID,
			Lens:      lens,
			Limit:     pageLimit,
		}, fetchRoots, 0, lens)
	case idParent:
		m.notice = "nothing further to open"
		return m, nil
	default:
		col := m.columnPtr(focus)
		depth := m.depthOf(focus)
		if col == nil || depth < 0 || len(col.rows) == 0 || col.selected < 0 || col.selected >= len(col.rows) {
			m.notice = "nothing further to open"
			return m, nil
		}
		lens := ""
		if m.catIndex >= 0 && m.catIndex < len(rootCategories) {
			lens = rootCategories[m.catIndex]
		}
		return m.fetch(presentation.ViewQuery{
			SessionID: m.sessionID,
			Lens:      lens,
			FocusID:   col.rows[col.selected].id,
			Limit:     pageLimit,
		}, fetchChildren, depth, lens)
	}
}

func (m Model) fetch(query presentation.ViewQuery, kind fetchKind, depth int, lens string) (Model, tea.Cmd) {
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.seq++
	seq := m.seq
	m.notice = ""
	client := m.client
	cmd := func() tea.Msg {
		defer cancel()
		if client == nil {
			return viewMsg{seq: seq, kind: kind, depth: depth, lens: lens, err: fmt.Errorf("view client is required")}
		}
		view, err := client.GetView(ctx, query)
		return viewMsg{seq: seq, kind: kind, depth: depth, lens: lens, view: view, err: err}
	}
	return m, cmd
}

func (m Model) apply(msg viewMsg) (Model, tea.Cmd) {
	if msg.seq != m.seq {
		return m, nil
	}
	if msg.err != nil {
		m.notice = msg.err.Error()
		return m, nil
	}
	view := msg.view
	if view.SessionID != "" && view.SessionID != m.sessionID {
		m.notice = "session mismatch"
		return m, nil
	}
	if view.GraphVersion < m.graphVersion {
		return m, nil
	}
	if view.Lens != "" && msg.lens != "" && view.Lens != msg.lens {
		m.notice = "lens mismatch"
		return m, nil
	}
	switch msg.kind {
	case fetchRoots:
		rows := rowsFromEntries(view.Entries)
		if len(rows) == 0 {
			rows = rowsFromRefs(view.Roots)
		}
		m.levels = []column{{
			id:      levelID(0),
			name:    "roots",
			rows:    rows,
			partial: view.HasMore,
		}}
		m.parent = nil
		m.graphVersion = view.GraphVersion
		m.logicalFocus = levelID(0)
		m.notice = ""
		if view.HasMore && view.NextCursor != "" {
			return m.fetch(presentation.ViewQuery{
				SessionID: m.sessionID,
				Lens:      msg.lens,
				Cursor:    view.NextCursor,
				Limit:     pageLimit,
			}, fetchMore, 0, msg.lens)
		}
	case fetchMore:
		if len(m.levels) == 0 {
			m.levels = []column{{id: levelID(0), name: "roots"}}
		}
		m.levels[0].rows = append(m.levels[0].rows, rowsFromEntries(view.Entries)...)
		m.levels[0].partial = view.HasMore
		m.graphVersion = view.GraphVersion
		m.notice = ""
		if view.HasMore && view.NextCursor != "" {
			return m.fetch(presentation.ViewQuery{
				SessionID: m.sessionID,
				Lens:      msg.lens,
				Cursor:    view.NextCursor,
				Limit:     pageLimit,
			}, fetchMore, 0, msg.lens)
		}
	case fetchChildren:
		m.graphVersion = view.GraphVersion
		if view.Parent != nil {
			parent := column{
				id:   idParent,
				name: "parent",
				rows: rowsFromRefs([]presentation.ViewNodeRef{*view.Parent}),
			}
			m.parent = &parent
		} else {
			m.parent = nil
		}
		if msg.depth >= 0 && msg.depth < len(m.levels) {
			m.levels = m.levels[:msg.depth+1]
		}
		next := rowsFromRefs(view.Next)
		if len(next) == 0 {
			m.relabel()
			m.notice = "nothing further to open"
			return m, nil
		}
		m.levels = append(m.levels, column{
			id:   levelID(msg.depth + 1),
			name: "next",
			rows: next,
		})
		m.relabel()
		m.logicalFocus = m.levels[len(m.levels)-1].id
		m.notice = ""
	}
	return m, nil
}

func (m *Model) relabel() {
	for i := range m.levels {
		m.levels[i].id = levelID(i)
		switch {
		case i == 0:
			m.levels[i].name = "roots"
		case i == len(m.levels)-1:
			m.levels[i].name = "next"
		default:
			m.levels[i].name = "column"
		}
	}
}

func (m *Model) columnPtr(id string) *column {
	if m.parent != nil && m.parent.id == id {
		return m.parent
	}
	for i := range m.levels {
		if m.levels[i].id == id {
			return &m.levels[i]
		}
	}
	return nil
}

func (m Model) depthOf(id string) int {
	for i := range m.levels {
		if m.levels[i].id == id {
			return i
		}
	}
	return -1
}

func (m Model) allPanels() []column {
	cat := column{
		id:       idCategories,
		name:     "categories",
		rows:     categoryRows(),
		selected: m.catIndex,
		scroll:   m.catScroll,
	}
	out := []column{cat}
	if m.parent != nil {
		out = append(out, *m.parent)
	}
	out = append(out, m.levels...)
	return out
}

func (m Model) visiblePanels() []column {
	panels := m.allPanels()
	width := m.width
	if width <= 0 {
		width = defaultWidth
	}
	active := activeID(panels)
	for len(panels) > 1 && width/len(panels) < minPanelWidth {
		next := make([]column, 0, len(panels)-1)
		removed := false
		for _, p := range panels {
			if !removed && p.id != active {
				removed = true
				continue
			}
			next = append(next, p)
		}
		if !removed {
			break
		}
		panels = next
	}
	return panels
}

func (m Model) layout() (panels []column, focus string, contentWidth int) {
	panels = m.visiblePanels()
	focus = shownID(m.logicalFocus, panels)
	term := m.width
	if term <= 0 {
		term = defaultWidth
	}
	n := len(panels)
	if n < 1 {
		n = 1
	}
	contentWidth = term/n - 2
	if contentWidth < 18 {
		contentWidth = 18
	}
	return panels, focus, contentWidth
}

func (m Model) sync() Model {
	panels, focus, contentWidth := m.layout()
	body := " "
	for _, p := range panels {
		if p.id == focus {
			body = formatColumn(p)
			break
		}
	}
	lines := strings.Count(body, "\n") + 1
	height := lines
	limit := m.height - 4
	if limit < 8 {
		limit = 8
	}
	if height > limit {
		height = limit
	}
	if height < 1 {
		height = 1
	}
	if contentWidth < 1 {
		contentWidth = 1
	}
	m.vp.SetWidth(contentWidth)
	m.vp.SetHeight(height)
	m.vp.SetContent(body)
	m.vp.SetYOffset(0)
	return m
}

func activeID(panels []column) string {
	id := ""
	for _, p := range panels {
		if strings.HasPrefix(p.id, "level:") {
			id = p.id
		}
	}
	if id == "" && len(panels) > 0 {
		return panels[len(panels)-1].id
	}
	return id
}

func shownID(logical string, panels []column) string {
	if logical == "" {
		logical = idCategories
	}
	for _, p := range panels {
		if p.id == logical {
			return logical
		}
	}
	if len(panels) == 0 {
		return idCategories
	}
	return panels[len(panels)-1].id
}

func panelName(id string, panels []column) string {
	for _, p := range panels {
		if p.id == id {
			return p.name
		}
	}
	return "categories"
}

func categoryRows() []row {
	rows := make([]row, len(rootCategories))
	for i, name := range rootCategories {
		rows[i] = row{id: review.NodeID(name), title: name}
	}
	return rows
}

func rowsFromEntries(entries []presentation.ViewEntry) []row {
	out := make([]row, 0, len(entries))
	for _, entry := range entries {
		out = append(out, row{
			id:         entry.Node.ID,
			title:      entry.Node.Title,
			provenance: string(entry.Provenance),
			assessment: string(entry.Assessment),
		})
	}
	return out
}

func rowsFromRefs(refs []presentation.ViewNodeRef) []row {
	out := make([]row, 0, len(refs))
	for _, ref := range refs {
		out = append(out, row{id: ref.ID, title: ref.Title})
	}
	return out
}

func formatColumn(p column) string {
	if len(p.rows) == 0 {
		return " "
	}
	parts := make([]string, len(p.rows))
	for i, item := range p.rows {
		parts[i] = formatRow(item, i == p.selected)
	}
	return strings.Join(parts, "\n")
}

func formatRow(item row, selected bool) string {
	mark := "  "
	if selected {
		mark = "> "
	}
	lines := []string{mark + item.title}
	if item.provenance != "" {
		lines = append(lines, "  "+item.provenance)
	}
	if item.assessment != "" {
		lines = append(lines, "  "+item.assessment)
	}
	return strings.Join(lines, "\n")
}

func frame(p column, focused bool, width int, body string) string {
	border := lipgloss.NormalBorder()
	if focused {
		border = lipgloss.DoubleBorder()
	}
	title := p.name
	if p.partial {
		title += " partial"
	}
	if width < 1 {
		width = 1
	}
	return lipgloss.NewStyle().Border(border).Width(width).Render(title + "\n" + body)
}

func levelID(i int) string {
	return fmt.Sprintf("level:%d", i)
}
