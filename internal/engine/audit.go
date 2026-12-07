package engine

import (
	"errors"
	"math"
	"math/rand"
	"sort"
	"strings"
	"time"
)

// EscapeCause classifies why an escaped defect passed automated verification.
type EscapeCause string

const (
	CauseNone            EscapeCause = "no_defect"
	CauseInadequateCheck EscapeCause = "inadequate_check"
	CauseWrongSpec       EscapeCause = "wrong_spec"
	CauseEnvAssumption   EscapeCause = "env_assumption_violated"
	CauseInfraFailure    EscapeCause = "verification_infra_failure"
)

// AuditRecord stores one non-blocking post-merge audit outcome.
type AuditRecord struct {
	ID           string      `json:"id"`
	HeadSHA      string      `json:"headSha"`
	MatchedClass string      `json:"matchedClass,omitempty"`
	AuditorID    string      `json:"auditorId"`
	DefectFound  bool        `json:"defectFound"`
	Cause        EscapeCause `json:"cause"`
	Notes        string      `json:"notes,omitempty"`
	RecordedAt   time.Time   `json:"recordedAt"`
}

// AuditSummary aggregates empirical escape rate and root causes across audited merges.
type AuditSummary struct {
	TotalAudited int                 `json:"totalAudited"`
	DefectsFound int                 `json:"defectsFound"`
	EscapeRate   float64             `json:"escapeRate"`
	ByCause      map[EscapeCause]int `json:"byCause"`
}

// ValidateAuditRecord checks required identity and cause consistency.
func ValidateAuditRecord(r AuditRecord) error {
	if strings.TrimSpace(r.ID) == "" || strings.TrimSpace(r.HeadSHA) == "" || strings.TrimSpace(r.AuditorID) == "" {
		return errors.New("audit id, headSha, and auditorId are required")
	}
	switch r.Cause {
	case CauseNone:
		if r.DefectFound {
			return errors.New("defectFound requires a non-empty escape cause")
		}
		return nil
	case CauseInadequateCheck, CauseWrongSpec, CauseEnvAssumption, CauseInfraFailure:
		if !r.DefectFound {
			return errors.New("escape cause requires defectFound=true")
		}
		return nil
	default:
		return errors.New("unknown escape cause")
	}
}

// SelectAuditSample returns a deterministic seeded subset of candidates at the requested sampling rate.
func SelectAuditSample(candidates []string, rate float64, seed int64) []string {
	if len(candidates) == 0 || rate <= 0 {
		return nil
	}
	if rate > 1 {
		rate = 1
	}
	pool := append([]string(nil), candidates...)
	sort.Strings(pool)
	rng := rand.New(rand.NewSource(seed))
	rng.Shuffle(len(pool), func(i, j int) { pool[i], pool[j] = pool[j], pool[i] })

	k := int(math.Round(float64(len(pool)) * rate))
	if k < 1 {
		k = 1
	}
	if k > len(pool) {
		k = len(pool)
	}
	sample := append([]string(nil), pool[:k]...)
	sort.Strings(sample)
	return sample
}

// SummarizeAudits computes escape rate and root-cause totals.
func SummarizeAudits(records []AuditRecord) AuditSummary {
	summary := AuditSummary{
		TotalAudited: len(records),
		ByCause:      map[EscapeCause]int{},
	}
	for _, r := range records {
		if r.DefectFound {
			summary.DefectsFound++
			summary.ByCause[r.Cause]++
		}
	}
	if summary.TotalAudited > 0 {
		summary.EscapeRate = float64(summary.DefectsFound) / float64(summary.TotalAudited)
	}
	return summary
}
