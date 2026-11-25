package tui

import (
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
	changeSummary string
	intentTitle   string
	intentSummary string
	files         []reviewFile
	risks         []reviewNote
	questions     []reviewNote
	assess        map[string]string
	category      string
	row           int
	fileID        string
	risksOpen     bool
	focus         int
	scroll        map[string]int
	width, height int
	showAfter     bool
}

func NewReview(g review.Graph, blobs map[string]walk.Blob) ReviewScreen {
	m := ReviewScreen{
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
			m.changeSummary = n.Summary
		case review.NodeTypeIntent:
			m.intentTitle, m.intentSummary = n.Title, n.Summary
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
		}
	}
	m.assess = assessments(g)
	if len(m.files) > 0 {
		m.fileID = m.files[0].id
		m.scroll[m.fileID] = walk.FirstChange(m.aligned())
	}
	return m
}

func noteFile(g review.Graph, id review.NodeID) string {
	for _, e := range g.Edges {
		if e.FromID == id {
			return string(e.ToID)
		}
	}
	return ""
}

func assessments(g review.Graph) map[string]string {
	out := make(map[string]string, len(g.Assessments))
	for _, a := range g.Assessments {
		name := dimCategory(a.Dimension)
		out[name] = impactLabel(a.Status) + " — " + a.Rationale
	}
	return out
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
		if m.row == 1 {
			return m.intentSummary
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
		if m.row >= 0 && m.row < len(notes) {
			return notes[m.row], true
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

func (m ReviewScreen) Move(delta int) ReviewScreen {
	if m.focus == focusCode {
		return m
	}
	m2 := m
	m2.row += delta
	if m2.row < 0 {
		m2.row = 0
	}
	if m.category == "Zachowanie" && m.focus == focusList && len(m2.files) > 0 {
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
	return m2
}

func (m ReviewScreen) Tab(back bool) ReviewScreen {
	return m
}

func (m ReviewScreen) OpenRisks() ReviewScreen {
	m2 := m
	if m.category == "Zachowanie" && m.row >= 0 && m.row < len(m.files) {
		m2.risksOpen = true
		m2.focus = focusRisks
		m2.row = 0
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
	n := len(reviewCategories)
	idx := categoryIndex(m.category)
	idx = (idx + delta%n + n) % n
	m2.category = reviewCategories[idx]
	m2.row = 0
	return m2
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