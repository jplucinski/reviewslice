package tui

import (
	"fmt"
	"strings"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/walk"
)

func formatTriageBanner(report engine.TriageReport) string {
	switch report.Outcome {
	case engine.TriageAutoAcceptable:
		return fmt.Sprintf("AUTHORIZED CLASS: %s (by %s) — eligible for auto-accept", report.MatchedClass, report.AuthorizedBy)
	case engine.TriageManualRequired:
		if len(report.Escalations) == 0 {
			return "EXCEPTION: manual review required"
		}
		first := report.Escalations[0]
		extra := ""
		if len(report.Escalations) > 1 {
			extra = fmt.Sprintf(" (+%d more)", len(report.Escalations)-1)
		}
		if first.Path != "" {
			return fmt.Sprintf("EXCEPTION: manual review required — %s (%s)%s", first.Code, first.Path, extra)
		}
		return fmt.Sprintf("EXCEPTION: manual review required — %s%s", first.Code, extra)
	default:
		return ""
	}
}

func (m ReviewScreen) WithTriage(report engine.TriageReport) ReviewScreen {
	r := report
	m.triage = &r

	if report.Outcome == engine.TriageAutoAcceptable {
		m.category = "Cel"
		m.row = 0
		m.risksOpen = false
		return m
	}

	for _, esc := range report.Escalations {
		if strings.TrimSpace(esc.Path) == "" {
			continue
		}
		for i, f := range m.files {
			if f.title == esc.Path {
				m.category = "Zachowanie"
				m.row = i
				m.fileID = f.id
				m.scroll[m.fileID] = walk.FirstChange(m.aligned())
				if m.width >= 120 {
					m.risksOpen = true
				}
				return m
			}
		}
	}
	return m
}
