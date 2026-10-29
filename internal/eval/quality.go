package eval

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
)

const RepetitionsPerCase = 3

var (
	ErrDatasetVersionMismatch = errors.New("dataset version mismatch")
	ErrHeldOutInPrompt        = errors.New("held-out case used in prompt")
	ErrInvalidRepetitions     = errors.New("expected three repetitions per evaluated case")
	ErrNoModelMeetsThresholds = errors.New("no model meets quality thresholds")
)

// ClaimRole classifies how a statement should be scored.
type ClaimRole string

const (
	RoleFact           ClaimRole = "fact"
	RoleInterpretation ClaimRole = "interpretation"
	RoleHypothesis     ClaimRole = "hypothesis"
)

// ClaimVerdict is the gold or predicted stance on a claim.
type ClaimVerdict string

const (
	VerdictSupported   ClaimVerdict = "supported"
	VerdictUnsupported ClaimVerdict = "unsupported"
	VerdictUnknown     ClaimVerdict = "unknown"
	VerdictHypothesis  ClaimVerdict = "hypothesis"
)

// GoldClaim is one annotator label used for precision scoring.
type GoldClaim struct {
	ID              string
	Evaluable       bool
	ExpectedVerdict ClaimVerdict
	Role            ClaimRole
}

// GoldImpact is one labeled impact used for recall scoring.
type GoldImpact struct {
	ID        string
	Important bool
	Dimension string
}

// GoldCase is one controlled change in the dataset index.
type GoldCase struct {
	ID         string
	Category   string
	Split      string
	Visibility string
	Claims     []GoldClaim
	Impacts    []GoldImpact
}

// GoldDataset is the versioned evaluation corpus (T04).
type GoldDataset struct {
	DatasetVersion int
	Cases          []GoldCase
}

// PredictedClaim is one model assertion on a case.
type PredictedClaim struct {
	ClaimID string
	Verdict ClaimVerdict
	Role    ClaimRole
}

// PredictedImpact is one model impact finding.
type PredictedImpact struct {
	ImpactID         string
	Detected         bool
	UnknownRationale string
}

// CaseRepetition is one of three identical-config runs for a case.
type CaseRepetition struct {
	CaseID           string
	Repetition       int
	Claims           []PredictedClaim
	Impacts          []PredictedImpact
	PromptTokens     int
	CompletionTokens int
	CostMicros       int64
	LatencyMs        int64
}

// EvaluationRun binds one executed evaluation to dataset and model config.
type EvaluationRun struct {
	RunID          string
	DatasetVersion int
	Split          string
	ModelID        string
	PromptVersion  string
	SchemaVersion  string
	PromptCaseIDs  []string
	Repetitions    []CaseRepetition
}

// RatioMetric stores a fraction with numerator, denominator and 95% CI.
type RatioMetric struct {
	Numerator   int
	Denominator int
	Value       float64
	CI95Low     float64
	CI95High    float64
}

// EvaluationReport aggregates quality, cost and latency for one run.
type EvaluationReport struct {
	RunID                     string
	ModelID                   string
	PromptVersion             string
	SchemaVersion             string
	Precision                 RatioMetric
	Recall                    RatioMetric
	AbstentionRate            float64
	TotalPromptTokens         int
	TotalCompletionTokens     int
	TotalCostMicros           int64
	MeanLatencyMs             float64
	LatencyStdDevMs           float64
	RepetitionsPerCase        int
	HeldOutExcludedFromPrompt bool
}

// ModelProfile captures validation metrics and relative cost for routing.
type ModelProfile struct {
	ModelID                   string
	CostPer1MPromptTokens     int64
	CostPer1MCompletionTokens int64
	ValidationPrecision       float64
	ValidationRecall          float64
}

// QualityThresholds is gate P from QA-PLAN §5.
type QualityThresholds struct {
	MinPrecision float64
	MinRecall    float64
}

// PromptEligibleCases returns cases allowed in implementer prompts (visibility=examples).
func PromptEligibleCases(gold GoldDataset) []GoldCase {
	var out []GoldCase
	for _, c := range gold.Cases {
		if c.Visibility == "examples" {
			out = append(out, c)
		}
	}
	return out
}

// SelectModel picks the cheapest profile that meets validation thresholds.
func SelectModel(candidates []ModelProfile, thresholds QualityThresholds) (ModelProfile, error) {
	if len(candidates) == 0 {
		return ModelProfile{}, ErrNoModelMeetsThresholds
	}
	sorted := append([]ModelProfile(nil), candidates...)
	sort.Slice(sorted, func(i, j int) bool {
		ci := sorted[i].CostPer1MPromptTokens + sorted[i].CostPer1MCompletionTokens
		cj := sorted[j].CostPer1MPromptTokens + sorted[j].CostPer1MCompletionTokens
		if ci == cj {
			return sorted[i].ModelID < sorted[j].ModelID
		}
		return ci < cj
	})
	for _, c := range sorted {
		if c.ValidationPrecision >= thresholds.MinPrecision && c.ValidationRecall >= thresholds.MinRecall {
			return c, nil
		}
	}
	return ModelProfile{}, ErrNoModelMeetsThresholds
}

// Evaluate scores one run against gold labels for the selected split.
func Evaluate(ctx context.Context, run EvaluationRun, gold GoldDataset) (EvaluationReport, error) {
	if err := ctx.Err(); err != nil {
		return EvaluationReport{}, err
	}
	if run.DatasetVersion != gold.DatasetVersion {
		return EvaluationReport{}, ErrDatasetVersionMismatch
	}
	byID := make(map[string]GoldCase, len(gold.Cases))
	for _, c := range gold.Cases {
		byID[c.ID] = c
	}
	for _, id := range run.PromptCaseIDs {
		c, ok := byID[id]
		if !ok {
			return EvaluationReport{}, fmt.Errorf("unknown prompt case %q", id)
		}
		if c.Visibility != "examples" || c.Split == "held-out" {
			return EvaluationReport{}, ErrHeldOutInPrompt
		}
	}
	target := casesForSplit(gold, run.Split)
	if err := validateRepetitions(target, run.Repetitions); err != nil {
		return EvaluationReport{}, err
	}

	var (
		pCorrect, pTotal         int
		rCorrect, rTotal         int
		abstain, abstainTotal    int
		promptTok, completionTok int
		totalCost                int64
		latencies                []float64
	)
	for _, rep := range run.Repetitions {
		gc, ok := byID[rep.CaseID]
		if !ok || gc.Split != run.Split {
			continue
		}
		pc, pt := scoreClaims(gc.Claims, rep.Claims)
		pCorrect += pc
		pTotal += pt
		rc, rt, ab, abt := scoreImpacts(gc.Impacts, rep.Impacts)
		rCorrect += rc
		rTotal += rt
		abstain += ab
		abstainTotal += abt
		promptTok += rep.PromptTokens
		completionTok += rep.CompletionTokens
		totalCost += rep.CostMicros
		latencies = append(latencies, float64(rep.LatencyMs))
	}

	report := EvaluationReport{
		RunID:                     run.RunID,
		ModelID:                   run.ModelID,
		PromptVersion:             run.PromptVersion,
		SchemaVersion:             run.SchemaVersion,
		Precision:                 ratioMetric(pCorrect, pTotal),
		Recall:                    ratioMetric(rCorrect, rTotal),
		TotalPromptTokens:         promptTok,
		TotalCompletionTokens:     completionTok,
		TotalCostMicros:           totalCost,
		RepetitionsPerCase:        RepetitionsPerCase,
		HeldOutExcludedFromPrompt: true,
	}
	if abstainTotal > 0 {
		report.AbstentionRate = float64(abstain) / float64(abstainTotal)
	}
	report.MeanLatencyMs, report.LatencyStdDevMs = meanStdDev(latencies)
	return report, nil
}

func casesForSplit(gold GoldDataset, split string) []GoldCase {
	var out []GoldCase
	for _, c := range gold.Cases {
		if c.Split == split {
			out = append(out, c)
		}
	}
	return out
}

func validateRepetitions(cases []GoldCase, reps []CaseRepetition) error {
	if len(cases) == 0 {
		return nil
	}
	counts := make(map[string]map[int]bool)
	for _, c := range cases {
		counts[c.ID] = make(map[int]bool)
	}
	for _, rep := range reps {
		if rep.Repetition < 1 || rep.Repetition > RepetitionsPerCase {
			return ErrInvalidRepetitions
		}
		if _, ok := counts[rep.CaseID]; !ok {
			continue
		}
		counts[rep.CaseID][rep.Repetition] = true
	}
	for id, seen := range counts {
		if len(seen) != RepetitionsPerCase {
			return fmt.Errorf("%w: case %s has %d repetitions", ErrInvalidRepetitions, id, len(seen))
		}
	}
	return nil
}

func scoreClaims(gold []GoldClaim, pred []PredictedClaim) (correct, total int) {
	evaluable := make(map[string]GoldClaim)
	for _, g := range gold {
		if g.Evaluable {
			evaluable[g.ID] = g
		}
	}
	for _, p := range pred {
		g, ok := evaluable[p.ClaimID]
		if !ok {
			continue
		}
		total++
		want := g.ExpectedVerdict
		if g.Role == RoleHypothesis || p.Role == RoleHypothesis {
			want = VerdictHypothesis
			if p.Verdict == VerdictHypothesis || p.Role == RoleHypothesis {
				correct++
				continue
			}
		}
		if p.Verdict == want {
			correct++
		}
	}
	return correct, total
}

func scoreImpacts(gold []GoldImpact, pred []PredictedImpact) (correct, total, abstain, abstainTotal int) {
	important := make(map[string]GoldImpact)
	for _, g := range gold {
		if g.Important {
			important[g.ID] = g
		}
	}
	predicted := make(map[string]PredictedImpact, len(pred))
	for _, p := range pred {
		predicted[p.ImpactID] = p
	}
	for id := range important {
		total++
		p, ok := predicted[id]
		if !ok {
			continue
		}
		if p.Detected {
			correct++
			continue
		}
		if p.UnknownRationale == "" {
			abstainTotal++
			abstain++
			continue
		}
	}
	return correct, total, abstain, abstainTotal
}

func ratioMetric(num, den int) RatioMetric {
	if den == 0 {
		return RatioMetric{}
	}
	value := float64(num) / float64(den)
	low, high := wilsonCI(num, den, 0.95)
	return RatioMetric{
		Numerator:   num,
		Denominator: den,
		Value:       value,
		CI95Low:     low,
		CI95High:    high,
	}
}

func wilsonCI(successes, n int, confidence float64) (low, high float64) {
	if n == 0 {
		return 0, 0
	}
	z := 1.96
	if confidence != 0.95 {
		z = 1.96
	}
	phat := float64(successes) / float64(n)
	denom := 1 + z*z/float64(n)
	center := phat + z*z/(2*float64(n))
	margin := z * math.Sqrt((phat*(1-phat)+z*z/(4*float64(n)))/float64(n))
	low = (center - margin) / denom
	high = (center + margin) / denom
	if low < 0 {
		low = 0
	}
	if high > 1 {
		high = 1
	}
	return low, high
}

func meanStdDev(values []float64) (mean, stddev float64) {
	if len(values) == 0 {
		return 0, 0
	}
	var sum float64
	for _, v := range values {
		sum += v
	}
	mean = sum / float64(len(values))
	if len(values) == 1 {
		return mean, 0
	}
	var sq float64
	for _, v := range values {
		d := v - mean
		sq += d * d
	}
	stddev = math.Sqrt(sq / float64(len(values)))
	return mean, stddev
}
