package analysis

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
)

// ErrInvalidBudget means the profile cannot reserve output or fit fixed overhead.
var ErrInvalidBudget = errors.New("invalid context budget")

// catalogOmissions is implemented by source indexes that track skipped paths.
type catalogOmissions interface {
	Omissions() []source.Omission
}

// BuildContext plans source excerpts and preserves injected deterministic facts.
// It does not run detectors; facts must come from pipeline.CollectFacts or tests.
func BuildContext(ctx context.Context, task Task, catalog source.Catalog, facts source.FactBatch, budget Budget) (ContextPackage, error) {
	if err := ctx.Err(); err != nil {
		return ContextPackage{}, err
	}
	if err := budget.validate(); err != nil {
		return ContextPackage{}, err
	}
	if catalog == nil {
		return ContextPackage{}, fmt.Errorf("catalog is required")
	}

	snap := facts.Snapshot
	if snap.RepoID == "" {
		snap = review.SnapshotRef{}
	}

	omissions := catalogOmissionList(catalog)
	plan := PlanFull
	diagnostics := make([]source.Diagnostic, 0)

	selectedFacts, lensOmissions := filterFactsByLens(facts, task.Lens)
	omissions = append(omissions, lensOmissions...)

	paths, pathOmissions, split := planChangedPaths(task, selectedFacts, omissions)
	omissions = append(omissions, pathOmissions...)
	if split {
		plan = PlanSplit
	}

	fragments, codeTokens, fragmentPlan, buildOmissions, err := selectSources(ctx, catalog, selectedFacts, paths, task.Focus, budget.codeAllowance())
	if err != nil {
		return ContextPackage{}, err
	}
	omissions = append(omissions, buildOmissions...)
	if fragmentPlan == PlanFragment {
		if plan == PlanFull {
			plan = PlanFragment
		}
	} else if fragmentPlan == PlanSplit && plan != PlanSplit {
		plan = PlanSplit
	}

	tokens := TokenBreakdown{
		Method:           EstimateMethod,
		IsEstimate:       true,
		Host:             budget.Host,
		Tools:            budget.Tools,
		Spec:             budget.Spec,
		Code:             codeTokens,
		ToolHistory:      0,
		OutputReserve:    budget.OutputReserve,
		Safety:           budget.Safety,
		Window:           budget.Window,
		CountedInput:     budget.Host + budget.Tools + budget.Spec + codeTokens,
		CountedWithTools: budget.Host + budget.Tools + budget.Spec + codeTokens + budget.OutputReserve + budget.Safety,
	}
	if tokens.CountedWithTools > budget.Window {
		diagnostics = append(diagnostics, source.Diagnostic{
			Code:    "context_overflow",
			Message: "input plus output reserve exceeds model window",
		})
	}

	sortOmissions(omissions)

	return ContextPackage{
		Snapshot: snap,
		Facts:    cloneFactBatch(facts),
		Sources:  fragments,
		Manifest: ContextManifest{
			Plan:        plan,
			Tokens:      tokens,
			Omissions:   omissions,
			Diagnostics: diagnostics,
		},
	}, nil
}

func (b Budget) validate() error {
	if b.Window <= 0 || b.OutputReserve <= 0 {
		return ErrInvalidBudget
	}
	if b.Host+b.Tools+b.Spec+b.OutputReserve+b.Safety > b.Window {
		return ErrInvalidBudget
	}
	return nil
}

func (b Budget) codeAllowance() int {
	fixed := b.Host + b.Tools + b.Spec + b.OutputReserve + b.Safety
	room := b.Window - fixed
	if room < 0 {
		return 0
	}
	if b.CodeCap > 0 && room > b.CodeCap {
		return b.CodeCap
	}
	return room
}

func catalogOmissionList(catalog source.Catalog) []source.Omission {
	if c, ok := catalog.(catalogOmissions); ok {
		return c.Omissions()
	}
	return nil
}

func factLens(f source.Fact) string {
	switch f.Kind {
	case "route", "event":
		return LensContracts
	case "constraint", "entity", "index", "migration":
		return LensData
	case "transaction", "bean", "async", "retry":
		return LensBehavior
	default:
		return LensUnassigned
	}
}

func filterFactsByLens(batch source.FactBatch, lens string) (source.FactBatch, []source.Omission) {
	if lens == "" {
		return batch, nil
	}
	out := source.FactBatch{
		SchemaVersion: batch.SchemaVersion,
		Snapshot:      batch.Snapshot,
		Diagnostics:   append([]source.Diagnostic(nil), batch.Diagnostics...),
	}
	omissions := make([]source.Omission, 0)
	for _, f := range batch.Facts {
		if factLens(f) == lens {
			out.Facts = append(out.Facts, f)
			continue
		}
		omissions = append(omissions, source.Omission{
			Path:   factSubjectPath(f),
			Reason: "split:symbol/lens:" + lens,
		})
	}
	return out, omissions
}

func factSubjectPath(f source.Fact) string {
	if len(f.SourceRefs) > 0 && f.SourceRefs[0].Path != "" {
		return f.SourceRefs[0].Path
	}
	return f.Subject
}

func planChangedPaths(task Task, facts source.FactBatch, existing []source.Omission) ([]string, []source.Omission, bool) {
	paths := uniquePaths(task.ChangedPaths)
	if len(paths) == 0 {
		paths = pathsFromFacts(facts)
	}
	if len(paths) <= MaxChangedPathsPerPlan {
		return paths, nil, false
	}
	sort.Strings(paths)
	kept := paths[:MaxChangedPathsPerPlan]
	omissions := make([]source.Omission, 0, len(paths)-MaxChangedPathsPerPlan)
	for _, p := range paths[MaxChangedPathsPerPlan:] {
		omissions = append(omissions, source.Omission{Path: p, Reason: "split:symbol/lens"})
	}
	omissions = append(omissions, existing...)
	return kept, omissions, true
}

func pathsFromFacts(batch source.FactBatch) []string {
	seen := map[string]struct{}{}
	var out []string
	for _, f := range batch.Facts {
		for _, ref := range f.SourceRefs {
			if ref.Path == "" {
				continue
			}
			if _, ok := seen[ref.Path]; ok {
				continue
			}
			seen[ref.Path] = struct{}{}
			out = append(out, ref.Path)
		}
	}
	sort.Strings(out)
	return out
}

func uniquePaths(paths []string) []string {
	seen := map[string]struct{}{}
	var out []string
	for _, p := range paths {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if _, ok := seen[p]; ok {
			continue
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

func selectSources(
	ctx context.Context,
	catalog source.Catalog,
	facts source.FactBatch,
	paths []string,
	focus []string,
	codeAllowance int,
) ([]SourceSlice, int, string, []source.Omission, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, "", nil, err
	}
	focusSet := map[string]struct{}{}
	for _, f := range focus {
		focusSet[f] = struct{}{}
	}

	type job struct {
		ref      review.SourceRef
		priority int
	}
	jobs := make([]job, 0)
	seen := map[string]struct{}{}
	addJob := func(ref review.SourceRef, priority int) {
		key := refKey(ref)
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		jobs = append(jobs, job{ref: ref, priority: priority})
	}

	for _, f := range facts.Facts {
		priority := 1
		if _, ok := focusSet[f.Subject]; ok {
			priority = 0
		}
		for _, ref := range f.SourceRefs {
			addJob(ref, priority)
		}
	}
	for _, path := range paths {
		addJob(review.SourceRef{Side: review.SideHead, Path: path}, 2)
	}

	sort.SliceStable(jobs, func(i, j int) bool { return jobs[i].priority < jobs[j].priority })

	fragments := make([]SourceSlice, 0, len(jobs))
	omissions := make([]source.Omission, 0)
	codeTokens := 0
	plan := PlanFull
	used := 0

	for _, job := range jobs {
		if err := ctx.Err(); err != nil {
			return nil, 0, "", nil, err
		}
		src, err := catalog.Lookup(job.ref)
		if err != nil {
			omissions = append(omissions, source.Omission{Path: job.ref.Path, Reason: "unreadable"})
			continue
		}
		text, coverage := sliceText(src.Bytes, job.ref)
		tokens := estimateTokens(text)
		if codeAllowance > 0 && used+tokens > codeAllowance {
			omissions = append(omissions, source.Omission{
				Path:   job.ref.Path,
				Reason: "budget:code",
			})
			plan = PlanSplit
			continue
		}
		used += tokens
		codeTokens = used
		if coverage == CoverageFragment {
			plan = PlanFragment
		}
		ref := job.ref
		if ref.ContentHash == "" {
			ref.ContentHash = src.ContentHash
		}
		fragments = append(fragments, SourceSlice{
			Ref:      ref,
			Coverage: coverage,
			Text:     text,
		})
	}

	return fragments, codeTokens, plan, omissions, nil
}

func refKey(ref review.SourceRef) string {
	return string(ref.Side) + "\x00" + ref.Path + "\x00" + string(ref.SymbolID) + "\x00" +
		fmt.Sprintf("%d-%d", ref.StartLine, ref.EndLine)
}

func sliceText(body []byte, ref review.SourceRef) (string, string) {
	if len(body) == 0 {
		return "", CoverageFull
	}
	if ref.StartLine <= 0 || ref.EndLine < ref.StartLine {
		return string(body), CoverageFull
	}
	lines := strings.Split(string(body), "\n")
	start := ref.StartLine - 1
	end := ref.EndLine
	if start >= len(lines) {
		return "", CoverageFragment
	}
	if end > len(lines) {
		end = len(lines)
	}
	return strings.Join(lines[start:end], "\n"), CoverageFragment
}

func estimateTokens(text string) int {
	if text == "" {
		return 0
	}
	n := len(text)
	return (n + 2) / 3
}

func cloneFactBatch(batch source.FactBatch) source.FactBatch {
	out := batch
	out.Facts = append([]source.Fact(nil), batch.Facts...)
	out.Diagnostics = append([]source.Diagnostic(nil), batch.Diagnostics...)
	for i := range out.Facts {
		out.Facts[i].SourceRefs = append([]review.SourceRef(nil), out.Facts[i].SourceRefs...)
	}
	return out
}

func sortOmissions(omissions []source.Omission) {
	sort.Slice(omissions, func(i, j int) bool {
		if omissions[i].Path == omissions[j].Path {
			return omissions[i].Reason < omissions[j].Reason
		}
		return omissions[i].Path < omissions[j].Path
	})
}
