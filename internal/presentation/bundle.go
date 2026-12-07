package presentation

import (
	"sort"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
)

// AcceptanceMode records how a snapshot satisfied review-by-exception criteria.
type AcceptanceMode string

const (
	ModeAutoAccepted   AcceptanceMode = "auto_accepted"
	ModeHumanException AcceptanceMode = "human_exception_review"
	ModeBlocked        AcceptanceMode = "blocked"
)

// BundleEvidence is one machine-checkable verification record inside a ProofBundle.
type BundleEvidence struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Outcome     string `json:"outcome"`
	ExecutionID string `json:"executionId,omitempty"`
	CheckOrigin string `json:"checkOrigin,omitempty"`
	AuthorityOK bool   `json:"authorityOk"`
	ExecutionOK bool   `json:"executionOk"`
	ReasoningOK bool   `json:"reasoningOk"`
}

// ProofBundle is the proof-carrying verification envelope bound to one snapshot revision.
type ProofBundle struct {
	HeadSHA        string           `json:"headSha"`
	BaseSHA        string           `json:"baseSha"`
	PolicyVersion  string           `json:"policyVersion"`
	AcceptanceMode AcceptanceMode   `json:"acceptanceMode"`
	MatchedClass   string           `json:"matchedClass,omitempty"`
	AuthorizedBy   string           `json:"authorizedBy,omitempty"`
	Reversibility  string           `json:"reversibility,omitempty"`
	Escalations    []string         `json:"escalations"`
	InvariantIDs   []string         `json:"invariantIds"`
	Evidence       []BundleEvidence `json:"evidence"`
}

// BuildProofBundle assembles a sorted, deterministic proof bundle for export and CI verification.
func BuildProofBundle(g review.Graph, triage engine.TriageReport, evidence []review.Evidence, decisions []engine.DecisionRecord) ProofBundle {
	b := ProofBundle{
		HeadSHA:       g.Snapshot.HeadSHA,
		BaseSHA:       g.Snapshot.BaseSHA,
		PolicyVersion: triage.PolicyVersion,
		MatchedClass:  triage.MatchedClass,
		AuthorizedBy:  triage.AuthorizedBy,
		Reversibility: string(triage.Reversibility),
		Escalations:   make([]string, 0, len(triage.Escalations)),
		InvariantIDs:  []string{},
		Evidence:      make([]BundleEvidence, 0, len(evidence)),
	}

	for _, esc := range triage.Escalations {
		line := esc.Code
		if esc.Path != "" {
			line += ":" + esc.Path
		}
		b.Escalations = append(b.Escalations, line)
	}
	sort.Strings(b.Escalations)

	for _, n := range g.Nodes {
		if n.Type == review.NodeTypeInvariant {
			b.InvariantIDs = append(b.InvariantIDs, string(n.ID))
		}
	}
	sort.Strings(b.InvariantIDs)

	for _, ev := range evidence {
		item := BundleEvidence{
			ID:          string(ev.ID),
			Kind:        string(ev.Kind),
			Outcome:     string(ev.Outcome),
			ExecutionID: ev.ExecutionID,
			CheckOrigin: string(ev.CheckOrigin),
		}
		if ev.Independence != nil {
			item.AuthorityOK = ev.Independence.AuthorityOK
			item.ExecutionOK = ev.Independence.ExecutionOK
			item.ReasoningOK = ev.Independence.ReasoningOK && !ev.Independence.CorrelatedReasoning
		}
		b.Evidence = append(b.Evidence, item)
	}
	sort.Slice(b.Evidence, func(i, j int) bool { return b.Evidence[i].ID < b.Evidence[j].ID })

	switch {
	case triage.Outcome == engine.TriageAutoAcceptable:
		b.AcceptanceMode = ModeAutoAccepted
	case hasHumanApproval(decisions, g.Snapshot.HeadSHA):
		b.AcceptanceMode = ModeHumanException
	default:
		b.AcceptanceMode = ModeBlocked
	}
	return b
}

func hasHumanApproval(decisions []engine.DecisionRecord, headSHA string) bool {
	for _, d := range decisions {
		if d.Actor.Kind == review.AuthorHuman && d.Snapshot.HeadSHA == headSHA && d.Status != "" {
			return true
		}
	}
	return false
}
