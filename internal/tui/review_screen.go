package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/walk"
)

var reviewCategories = []string{
	"Cel", "Zachowanie", "Architektura", "Dane", "Kontrakty", "Integracje",
	"Runtime", "Implementacja", "Dowody", "Ryzyka/Pytania", "Coverage",
}

const (
	focusList = iota
	focusRisks
	focusCode
)

type reviewFile struct {
	id, title, summary string
	before, after      string
}

type reviewNote struct {
	id, title, summary, fileID string
}

type ReviewScreen struct {
	changeTitle   string
	changeSummary string
	intentTitle   string
	intentSummary string
	invariants    []reviewNote
	files         []reviewFile
	risks         []reviewNote
	questions     []reviewNote
	topics        map[string][]reviewNote
	assess        map[string]string
	category      string
	row           int
	noteRow       int
	fileID        string
	risksOpen     bool
	focus         int
	scroll        map[string]int
	width, height int
	showAfter     bool
	formIn        FormInput
	form          *Form
	triage        *engine.TriageReport
}

func NewReview(g review.Graph, blobs map[string]walk.Blob) ReviewScreen {
	m := ReviewScreen{
		topics:    map[string][]reviewNote{},
		assess:    map[string]string{},
		scroll:    map[string]int{},
		width:     120,
		height:    36,
		showAfter: true,
		category:  "Zachowanie",
		focus:     focusList,
	}
	for _, n := range g.Nodes {
		switch n.Type {
		case review.NodeTypeChange:
			m.changeTitle, m.changeSummary = n.Title, n.Summary
		case review.NodeTypeIntent:
			m.intentTitle, m.intentSummary = n.Title, n.Summary
		case review.NodeTypeInvariant:
			m.invariants = append(m.invariants, reviewNote{
				id: string(n.ID), title: n.Title, summary: n.Summary, fileID: noteFile(g, n.ID),
			})
		case review.NodeTypeBehavior:
			b := blobs[string(n.ID)]
			m.files = append(m.files, reviewFile{
				id: string(n.ID), title: n.Title, summary: n.Summary,
				before: b.Before, after: b.After,
			})
		case review.NodeTypeRisk, review.NodeTypeQuestion:
			note := reviewNote{id: string(n.ID), title: n.Title, summary: n.Summary, fileID: noteFile(g, n.ID)}
			if n.Type == review.NodeTypeRisk {
				m.risks = append(m.risks, note)
			} else {
				m.questions = append(m.questions, note)
			}
		default:
			if cat := topicCategory(n.Type); cat != "" {
				m.topics[cat] = append(m.topics[cat], reviewNote{
					id: string(n.ID), title: n.Title, summary: n.Summary, fileID: noteFile(g, n.ID),
				})
			}
		}
	}
	m.assess = assessments(g)
	if len(m.files) > 0 {
		m.fileID = m.files[0].id
		m.scroll[m.fileID] = walk.FirstChange(m.aligned())
	}
	return m
}

func (m ReviewScreen) WithDecision(in FormInput) ReviewScreen {
	m.formIn = in
	return m
}

func (m ReviewScreen) Init() tea.Cmd { return nil }

func (m ReviewScreen) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case EngineMsg:
		if m.form == nil {
			return m, nil
		}
		next, cmd := m.form.Update(msg)
		if next.Closed() {
			m.form = nil
			return m, cmd
		}
		m.form = &next
		return m, cmd
	case tea.WindowSizeMsg:
		w, h := m.width, m.height
		if msg.Width > 0 {
			w = msg.Width
		}
		if msg.Height > 0 {
			h = msg.Height
		}
		return m.Resize(w, h), nil
	case tea.KeyPressMsg:
		return m.onKey(msg)
	default:
		return m, nil
	}
}

func (m ReviewScreen) onKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.form != nil {
		if k.Code == tea.KeyEsc {
			m.form = nil
			return m, nil
		}
		next, cmd := m.form.Update(k)
		if next.Closed() {
			m.form = nil
			return m, cmd
		}
		m.form = &next
		return m, cmd
	}
	switch k.String() {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "tab":
		return m.Tab(false), nil
	case "shift+tab":
		return m.Tab(true), nil
	case "up", "k":
		return m.Move(-1), nil
	case "down", "j":
		return m.Move(1), nil
	case "right", "l":
		if m.focus == focusCode && m.width < 80 {
			return m.ShowSide(true), nil
		}
		if m.focus == focusList && m.category == "Zachowanie" {
			return m.OpenRisks(), nil
		}
		return m, nil
	case "left", "h":
		if m.risksOpen {
			return m.CloseRisks(), nil
		}
		if m.focus == focusCode && m.width < 80 {
			return m.ShowSide(false), nil
		}
		return m, nil
	case "[":
		return m.CycleCategory(-1), nil
	case "]":
		return m.CycleCategory(1), nil
	case "r":
		return m.openDecision(), nil
	}
	return m, nil
}

func (m ReviewScreen) openDecision() ReviewScreen {
	if m.formIn.SessionID == "" {
		return m
	}
	in := m.formIn
	in.Target = "ch"
	form, err := OpenForm(ActionReviewOpen, in)
	if err != nil {
		return m
	}
	m.form = &form
	return m
}

func (m ReviewScreen) View() tea.View {
	view := tea.NewView(m.Render())
	view.AltScreen = true
	return view
}

func noteFile(g review.Graph, id review.NodeID) string {
	behaviors := behaviorIDs(g)
	for _, e := range g.Edges {
		if e.FromID == id && behaviors[e.ToID] {
			return string(e.ToID)
		}
	}
	return ""
}

func behaviorIDs(g review.Graph) map[review.NodeID]bool {
	out := make(map[review.NodeID]bool)
	for _, n := range g.Nodes {
		if n.Type == review.NodeTypeBehavior {
			out[n.ID] = true
		}
	}
	return out
}

func assessments(g review.Graph) map[string]string {
	out := make(map[string]string, len(g.Assessments))
	for _, a := range g.Assessments {
		name := dimCategory(a.Dimension)
		out[name] = impactLabel(a.Status) + " — " + a.Rationale
	}
	return out
}

func topicCategory(t review.NodeType) string {
	switch t {
	case review.NodeTypeArchitecture:
		return "Architektura"
	case review.NodeTypeData:
		return "Dane"
	case review.NodeTypeContract:
		return "Kontrakty"
	case review.NodeTypeIntegration:
		return "Integracje"
	case review.NodeTypeRuntime:
		return "Runtime"
	case review.NodeTypeImplementation:
		return "Implementacja"
	case review.NodeTypeEvidence:
		return "Dowody"
	default:
		return ""
	}
}

func dimCategory(d review.AssessmentDimension) string {
	switch d {
	case review.DimBehavior:
		return "Zachowanie"
	case review.DimArchitecture:
		return "Architektura"
	case review.DimData:
		return "Dane"
	case review.DimContracts:
		return "Kontrakty"
	case review.DimIntegrations:
		return "Integracje"
	case review.DimRuntime:
		return "Runtime"
	default:
		return string(d)
	}
}

func impactLabel(s review.ImpactStatus) string {
	switch s {
	case review.ImpactAffected:
		return "dotyczy"
	case review.ImpactUnaffected:
		return "nie dotyczy"
	case review.ImpactUnknown:
		return "nie wiadomo"
	case review.ImpactNotAnalyzed:
		return "nie sprawdzano"
	default:
		return string(s)
	}
}

func categoryIndex(name string) int {
	for i, c := range reviewCategories {
		if c == name {
			return i
		}
	}
	return 0
}

func (m ReviewScreen) fileTitle() string {
	for _, f := range m.files {
		if f.id == m.fileID {
			return f.title
		}
	}
	return ""
}

func (m ReviewScreen) aligned() []walk.AlignedLine {
	for _, f := range m.files {
		if f.id == m.fileID {
			return walk.Align(f.before, f.after)
		}
	}
	return nil
}

func (m ReviewScreen) sentence() string {
	if m.risksOpen && m.focus == focusRisks {
		if note, ok := m.selectedNote(); ok {
			return note.summary
		}
	}
	switch m.category {
	case "Ryzyka/Pytania":
		if note, ok := m.selectedNote(); ok {
			return note.summary
		}
	case "Cel":
		if m.intentTitle != "" {
			if m.row == 1 {
				return m.intentSummary
			}
			if idx := m.row - 2; idx >= 0 && idx < len(m.invariants) {
				return m.invariants[idx].summary
			}
		} else if idx := m.row - 1; idx >= 0 && idx < len(m.invariants) {
			return m.invariants[idx].summary
		}
	default:
		if notes := m.topics[m.category]; len(notes) > 0 && m.row >= 0 && m.row < len(notes) {
			return notes[m.row].summary
		}
	}
	return m.changeSummary
}

func (m ReviewScreen) fileNotes() []reviewNote {
	out := make([]reviewNote, 0, len(m.risks)+len(m.questions))
	for _, n := range m.risks {
		if n.fileID == m.fileID {
			out = append(out, n)
		}
	}
	for _, n := range m.questions {
		if n.fileID == m.fileID {
			out = append(out, n)
		}
	}
	return out
}

func (m ReviewScreen) selectedNote() (reviewNote, bool) {
	if m.risksOpen && m.focus == focusRisks {
		notes := m.fileNotes()
		if m.noteRow >= 0 && m.noteRow < len(notes) {
			return notes[m.noteRow], true
		}
		return reviewNote{}, false
	}
	n := m.row
	if n < len(m.risks) {
		return m.risks[n], true
	}
	n -= len(m.risks)
	if n < len(m.questions) {
		return m.questions[n], true
	}
	return reviewNote{}, false
}

func (m ReviewScreen) applySelectedNoteFile() ReviewScreen {
	m2 := m
	if notes := m2.topics[m2.category]; len(notes) > 0 {
		if m2.row >= 0 && m2.row < len(notes) && notes[m2.row].fileID != "" {
			return m2.useFile(notes[m2.row].fileID)
		}
		return m2
	}
	if m2.category != "Ryzyka/Pytania" {
		return m2
	}
	note, ok := m2.selectedNote()
	if !ok || note.fileID == "" {
		return m2
	}
	return m2.useFile(note.fileID)
}

func (m ReviewScreen) useFile(id string) ReviewScreen {
	m2 := m
	m2.fileID = id
	if _, ok := m2.scroll[id]; !ok {
		for _, f := range m2.files {
			if f.id == id {
				m2.scroll[id] = walk.FirstChange(walk.Align(f.before, f.after))
				break
			}
		}
	}
	return m2
}

func (m ReviewScreen) Move(delta int) ReviewScreen {
	m2 := m
	if m.focus == focusCode {
		lines := m.aligned()
		if len(lines) == 0 {
			return m2
		}
		cur := m2.scroll[m2.fileID] + delta
		if cur < 0 {
			cur = 0
		}
		if cur >= len(lines) {
			cur = len(lines) - 1
		}
		m2.scroll[m2.fileID] = cur
		return m2
	}
	if m.focus == focusRisks {
		m2.noteRow += delta
		notes := m2.fileNotes()
		if m2.noteRow < 0 {
			m2.noteRow = 0
		}
		if len(notes) > 0 && m2.noteRow >= len(notes) {
			m2.noteRow = len(notes) - 1
		}
		return m2
	}
	m2.row += delta
	if m2.row < 0 {
		m2.row = 0
	}
	switch m.category {
	case "Zachowanie":
		if len(m2.files) > 0 {
			if m2.row >= len(m2.files) {
				m2.row = len(m2.files) - 1
			}
			fid := m2.files[m2.row].id
			m2.fileID = fid
			if _, ok := m2.scroll[fid]; !ok {
				for _, f := range m2.files {
					if f.id == fid {
						m2.scroll[fid] = walk.FirstChange(walk.Align(f.before, f.after))
						break
					}
				}
			}
		}
	case "Ryzyka/Pytania":
		total := len(m2.risks) + len(m2.questions)
		if total > 0 && m2.row >= total {
			m2.row = total - 1
		}
		m2 = m2.applySelectedNoteFile()
	default:
		rows := m.listRows()
		if len(rows) > 0 && m2.row >= len(rows) {
			m2.row = len(rows) - 1
		}
		if len(m2.topics[m2.category]) > 0 {
			m2 = m2.applySelectedNoteFile()
		}
	}
	return m2
}

func (m ReviewScreen) Tab(back bool) ReviewScreen {
	foci := m.availableFocuses()
	if len(foci) == 0 {
		return m
	}
	idx := 0
	found := false
	for i, f := range foci {
		if f == m.focus {
			idx = i
			found = true
			break
		}
	}
	if !found {
		m2 := m
		m2.focus = foci[0]
		return m2
	}
	if len(foci) == 1 {
		return m
	}
	if back {
		idx = (idx - 1 + len(foci)) % len(foci)
	} else {
		idx = (idx + 1) % len(foci)
	}
	m2 := m
	m2.focus = foci[idx]
	return m2
}

func (m ReviewScreen) availableFocuses() []int {
	var out []int
	if m.showList() || m.width < 80 {
		out = append(out, focusList)
	}
	if m.risksOpen {
		out = append(out, focusRisks)
	}
	out = append(out, focusCode)
	return out
}

func (m ReviewScreen) OpenRisks() ReviewScreen {
	m2 := m
	if m.category == "Zachowanie" && m.row >= 0 && m.row < len(m.files) {
		m2.risksOpen = true
		m2.focus = focusRisks
		m2.noteRow = 0
	}
	return m2
}

func (m ReviewScreen) CloseRisks() ReviewScreen {
	m2 := m
	m2.risksOpen = false
	m2.focus = focusList
	for i, f := range m2.files {
		if f.id == m2.fileID {
			m2.row = i
			break
		}
	}
	return m2
}

func (m ReviewScreen) CycleCategory(delta int) ReviewScreen {
	m2 := m
	m2.risksOpen = false
	n := len(reviewCategories)
	idx := categoryIndex(m.category)
	idx = (idx + delta%n + n) % n
	m2.category = reviewCategories[idx]
	if m2.category == "Zachowanie" {
		for i, f := range m2.files {
			if f.id == m2.fileID {
				m2.row = i
				break
			}
		}
	} else {
		m2.row = 0
	}
	return m2.applySelectedNoteFile()
}

func (m ReviewScreen) Resize(width, height int) ReviewScreen {
	m2 := m
	m2.width = width
	m2.height = height
	return m2
}

func (m ReviewScreen) ShowSide(after bool) ReviewScreen {
	m2 := m
	m2.showAfter = after
	return m2
}

func (m ReviewScreen) Render() string {
	var header []string
	if m.triage != nil {
		if banner := formatTriageBanner(*m.triage); banner != "" {
			header = append(header, wrapCells(banner, m.width)...)
		}
	}
	sentence := m.wrappedSentence()
	if m.form != nil {
		sentence = wrapCells(m.changeTitle, m.width)
	}
	header = append(header, sentence...)
	panelH := m.height - len(header)
	if panelH < 1 {
		panelH = 1
	}
	var body string
	if m.width < 80 {
		body = m.renderNarrow(panelH)
	} else {
		body = m.renderWide(panelH)
	}
	out := strings.Join(append(header, strings.Split(body, "\n")...), "\n")
	return clipToHeight(out, m.height)
}

func clipToHeight(s string, height int) string {
	if height < 1 {
		height = 1
	}
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) <= height {
		return strings.Join(lines, "\n")
	}
	return strings.Join(lines[:height], "\n")
}

func (m ReviewScreen) wrappedSentence() []string {
	line := m.sentence()
	if m.risksOpen && m.width >= 80 && m.width < 120 {
		line = m.fileTitle() + ", " + line
	}
	return wrapCells(line, m.width)
}

func (m ReviewScreen) renderWide(panelH int) string {
	h := panelH
	if m.form != nil {
		return m.renderDecisionWide(h)
	}
	listW := 24
	notesW := 28
	budget := m.width
	if m.showList() {
		budget -= listW + 1
	}
	if m.risksOpen {
		budget -= notesW + 1
	}
	sideW := budget / 2
	if sideW < 12 {
		sideW = 12
	}
	var parts []string
	if m.showList() {
		focused := m.focus == focusList
		parts = append(parts, reviewRowsFrame(m.category, m.listRows(), m.row, focused, listW, h))
	}
	if m.risksOpen {
		focused := m.focus == focusRisks
		parts = append(parts, reviewRowsFrame("Ryzyka", m.noteRows(), m.noteRow, focused, notesW, h))
	}
	before, after := m.codeSides(sideW-2, h-2)
	codeFocus := m.focus == focusCode
	parts = append(parts,
		reviewFrame("przed", before, codeFocus, sideW),
		reviewFrame("po", after, codeFocus, sideW),
	)
	return lipgloss.JoinHorizontal(lipgloss.Top, parts...)
}

func (m ReviewScreen) renderNarrow(panelH int) string {
	if m.form != nil {
		return m.renderDecisionNarrow(panelH)
	}
	used := 0
	var head []string
	if !m.risksOpen {
		if line := m.narrowListLine(); line != "" {
			head = append(head, line)
			used++
		}
	}
	rest := panelH - used
	if rest < 3 {
		rest = 3
	}
	var parts []string
	parts = append(parts, head...)
	if m.risksOpen {
		riskH := rest / 2
		if riskH < 3 {
			riskH = 3
		}
		codeH := rest - riskH
		if codeH < 3 {
			codeH = 3
		}
		focused := m.focus == focusRisks
		parts = append(parts, reviewRowsFrame("Ryzyka", m.noteRows(), m.noteRow, focused, m.width, riskH))
		side := m.singleSide(m.width-2, codeH-2)
		codeFocus := m.focus == focusCode
		lab := "przed"
		if m.showAfter {
			lab = "po"
		}
		parts = append(parts, reviewFrame(lab, side, codeFocus, m.width))
		return strings.Join(parts, "\n")
	}
	side := m.singleSide(m.width-2, rest-2)
	codeFocus := m.focus == focusCode
	lab := "przed"
	if m.showAfter {
		lab = "po"
	}
	parts = append(parts, reviewFrame(lab, side, codeFocus, m.width))
	return strings.Join(parts, "\n")
}

func (m ReviewScreen) narrowListLine() string {
	rows := m.listRows()
	if len(rows) == 0 || m.row < 0 || m.row >= len(rows) {
		return ""
	}
	mark := "  "
	if m.focus == focusList {
		mark = "> "
	}
	text := rows[m.row]
	if m.category != "Zachowanie" {
		text = m.category + ": " + text
	}
	return clipCells(mark+text, m.width)
}

func (m ReviewScreen) renderDecisionWide(h int) string {
	formW := 36
	if m.width < 100 {
		formW = 28
	}
	sideW := (m.width - formW - 1) / 2
	if sideW < 12 {
		sideW = 12
	}
	before, after := m.codeSides(sideW-2, h-2)
	return lipgloss.JoinHorizontal(lipgloss.Top,
		m.decisionFrame(formW, h),
		reviewFrame("przed", before, false, sideW),
		reviewFrame("po", after, false, sideW),
	)
}

func (m ReviewScreen) renderDecisionNarrow(panelH int) string {
	formH := panelH / 2
	if formH < 8 {
		formH = 8
	}
	codeH := panelH - formH
	if codeH < 3 {
		codeH = 3
	}
	lab := "przed"
	if m.showAfter {
		lab = "po"
	}
	return m.decisionFrame(m.width, formH) + "\n" + reviewFrame(lab, m.singleSide(m.width-2, codeH-2), false, m.width)
}

func (m ReviewScreen) decisionFrame(width, height int) string {
	inner := height - 2
	if inner < 1 {
		inner = 1
	}
	lines := decisionFormDisplay(*m.form, width-2)
	if len(lines) > inner {
		lines = lines[len(lines)-inner:]
	}
	return reviewFrame("decyzja", joinLines(padLines(lines, inner)), true, width)
}

func (m ReviewScreen) showList() bool {
	return m.width >= 120 || (m.width >= 80 && !m.risksOpen)
}

func (m ReviewScreen) listRows() []string {
	switch m.category {
	case "Cel":
		rows := []string{m.changeTitle}
		if m.intentTitle != "" {
			rows = append(rows, m.intentTitle)
		}
		for _, inv := range m.invariants {
			rows = append(rows, inv.title)
		}
		return rows
	case "Zachowanie":
		rows := make([]string, len(m.files))
		for i, f := range m.files {
			rows[i] = f.title
		}
		return rows
	case "Ryzyka/Pytania":
		rows := make([]string, 0, len(m.risks)+len(m.questions))
		for _, n := range m.risks {
			rows = append(rows, n.title)
		}
		for _, n := range m.questions {
			rows = append(rows, n.title)
		}
		return rows
	default:
		if notes := m.topics[m.category]; len(notes) > 0 {
			rows := make([]string, len(notes))
			for i, n := range notes {
				rows[i] = n.title
			}
			return rows
		}
		if line, ok := m.assess[m.category]; ok {
			return []string{line}
		}
		return []string{"brak elementów"}
	}
}

func (m ReviewScreen) noteRows() []string {
	notes := m.fileNotes()
	if len(notes) == 0 {
		return []string{"brak"}
	}
	rows := make([]string, len(notes))
	for i, n := range notes {
		rows[i] = n.title
	}
	return rows
}

func (m ReviewScreen) currentFile() (reviewFile, bool) {
	for _, f := range m.files {
		if f.id == m.fileID {
			return f, true
		}
	}
	return reviewFile{}, false
}

func (m ReviewScreen) codeSides(colW, rows int) (string, string) {
	f, ok := m.currentFile()
	if !ok {
		blank := joinLines(padLines(nil, rows))
		return blank, blank
	}
	if f.before == "" && f.after != "" {
		left := []string{clipCells("Tego pliku wcześniej nie było", colW)}
		right := m.alignLines(f, colW)
		return joinLines(padFrom(left, rows)), joinLines(padFrom(right, rows))
	}
	if f.after == "" && f.before != "" {
		left := m.alignLinesBefore(f, colW)
		right := []string{clipCells("Plik został usunięty", colW)}
		return joinLines(padFrom(left, rows)), joinLines(padFrom(right, rows))
	}
	left, right := m.alignedSides(f, colW)
	return joinLines(padFrom(left, rows)), joinLines(padFrom(right, rows))
}

func (m ReviewScreen) singleSide(colW, rows int) string {
	f, ok := m.currentFile()
	if !ok {
		return joinLines(padLines(nil, rows))
	}
	if m.showAfter {
		if f.before == "" && f.after != "" {
			return joinLines(padFrom(m.afterOnly(f, colW), rows))
		}
		_, right := m.alignedSides(f, colW)
		return joinLines(padFrom(right, rows))
	}
	if f.after == "" && f.before != "" {
		return joinLines(padFrom(m.beforeOnly(f, colW), rows))
	}
	left, _ := m.alignedSides(f, colW)
	return joinLines(padFrom(left, rows))
}

func (m ReviewScreen) alignedSides(f reviewFile, colW int) (left, right []string) {
	lines := walk.Align(f.before, f.after)
	start := m.scroll[m.fileID]
	if start < 0 {
		start = 0
	}
	if start >= len(lines) {
		start = len(lines) - 1
	}
	if start < 0 {
		start = 0
	}
	for i := start; i < len(lines); i++ {
		line := lines[i]
		left = append(left, clipCells(markSide(line.Before, line.Kind), colW))
		right = append(right, clipCells(markSide(line.After, line.Kind), colW))
	}
	return left, right
}

func (m ReviewScreen) alignLines(f reviewFile, colW int) []string {
	lines := walk.Align(f.before, f.after)
	start := m.scroll[m.fileID]
	if start < 0 {
		start = 0
	}
	if len(lines) > 0 && start >= len(lines) {
		start = len(lines) - 1
	}
	var out []string
	for i := start; i < len(lines); i++ {
		line := lines[i]
		out = append(out, clipCells(markSide(line.After, line.Kind), colW))
	}
	return out
}

func (m ReviewScreen) alignLinesBefore(f reviewFile, colW int) []string {
	lines := walk.Align(f.before, f.after)
	start := m.scroll[m.fileID]
	if start < 0 {
		start = 0
	}
	if len(lines) > 0 && start >= len(lines) {
		start = len(lines) - 1
	}
	var out []string
	for i := start; i < len(lines); i++ {
		line := lines[i]
		out = append(out, clipCells(markSide(line.Before, line.Kind), colW))
	}
	return out
}

func (m ReviewScreen) afterOnly(f reviewFile, colW int) []string {
	return m.alignLines(f, colW)
}

func (m ReviewScreen) beforeOnly(f reviewFile, colW int) []string {
	return m.alignLinesBefore(f, colW)
}

func markSide(text string, kind walk.LineKind) string {
	mark := "  "
	if kind != walk.LineSame {
		mark = "! "
	}
	return mark + text
}

func reviewFrame(title, body string, focused bool, width int) string {
	border := lipgloss.NormalBorder()
	if focused {
		border = lipgloss.DoubleBorder()
	}
	if width < 1 {
		width = 1
	}
	return lipgloss.NewStyle().Border(border).Width(width).Render(clipCells(title, width-2) + "\n" + body)
}

func reviewRowsFrame(title string, rows []string, selected int, focused bool, width, height int) string {
	inner := height - 2
	if inner < 1 {
		inner = 1
	}
	start := 0
	if selected >= inner {
		start = selected - inner + 1
	}
	var body []string
	for i := start; i < len(rows) && len(body) < inner; i++ {
		mark := "  "
		if i == selected {
			mark = "> "
		}
		body = append(body, clipCells(mark+rows[i], width-2))
	}
	return reviewFrame(title, joinLines(padLines(body, inner)), focused, width)
}

func joinLines(lines []string) string {
	return strings.Join(lines, "\n")
}

func padLines(lines []string, n int) []string {
	out := append([]string(nil), lines...)
	for len(out) < n {
		out = append(out, "")
	}
	if len(out) > n {
		out = out[:n]
	}
	return out
}

func padFrom(lines []string, n int) []string {
	return padLines(lines, n)
}
