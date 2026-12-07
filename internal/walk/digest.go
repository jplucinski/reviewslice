package walk

import (
	"fmt"
	"sort"
	"strings"

	"github.com/jedrz/changegraph/internal/review"
)

// CommitSummary is the per-change summary fed into a multi-commit system digest.
type CommitSummary struct {
	HeadSHA         string
	Paths           []string
	Dimensions      []review.AssessmentDimension
	ContractChanges []string
	RiskTitles      []string
}

// PathCount pairs a repository path with how many commits touched it in the window.
type PathCount struct {
	Path  string `json:"path"`
	Count int    `json:"count"`
}

// BehavioralDigest summarizes cross-change behavior, contracts, and component boundary drift.
type BehavioralDigest struct {
	BaseSHA               string                             `json:"baseSha"`
	HeadSHA               string                             `json:"headSha"`
	CommitCount           int                                `json:"commitCount"`
	HotPaths              []PathCount                        `json:"hotPaths"`
	DimensionCounts       map[review.AssessmentDimension]int `json:"dimensionCounts"`
	ContractChanges       []string                           `json:"contractChanges"`
	CrossBoundaryWarnings []string                           `json:"crossBoundaryWarnings"`
}

// BuildDigest aggregates a window of commits to preserve shared awareness and surface architectural drift.
func BuildDigest(baseSHA, headSHA string, commits []CommitSummary) BehavioralDigest {
	d := BehavioralDigest{
		BaseSHA:               baseSHA,
		HeadSHA:               headSHA,
		CommitCount:           len(commits),
		DimensionCounts:       map[review.AssessmentDimension]int{},
		ContractChanges:       []string{},
		CrossBoundaryWarnings: []string{},
	}

	pathHits := map[string]int{}
	pairHits := map[string]int{}

	for _, c := range commits {
		for _, dim := range c.Dimensions {
			d.DimensionCounts[dim]++
		}
		d.ContractChanges = append(d.ContractChanges, c.ContractChanges...)

		modules := map[string]bool{}
		for _, p := range c.Paths {
			pathHits[p]++
			modules[topModule(p)] = true
		}
		modList := make([]string, 0, len(modules))
		for m := range modules {
			modList = append(modList, m)
		}
		sort.Strings(modList)
		for i := 0; i < len(modList); i++ {
			for j := i + 1; j < len(modList); j++ {
				pairHits[modList[i]+" <-> "+modList[j]]++
			}
		}
	}

	for p, cnt := range pathHits {
		d.HotPaths = append(d.HotPaths, PathCount{Path: p, Count: cnt})
	}
	sort.Slice(d.HotPaths, func(i, j int) bool {
		if d.HotPaths[i].Count != d.HotPaths[j].Count {
			return d.HotPaths[i].Count > d.HotPaths[j].Count
		}
		return d.HotPaths[i].Path < d.HotPaths[j].Path
	})

	sort.Strings(d.ContractChanges)

	for pair, cnt := range pairHits {
		if cnt >= 3 {
			d.CrossBoundaryWarnings = append(d.CrossBoundaryWarnings, fmt.Sprintf("%s co-changed in %d commits", pair, cnt))
		}
	}
	sort.Strings(d.CrossBoundaryWarnings)
	return d
}

func topModule(p string) string {
	clean := strings.TrimPrefix(strings.ReplaceAll(p, "\\", "/"), "./")
	if head, _, ok := strings.Cut(clean, "/"); ok {
		return head
	}
	return clean
}
