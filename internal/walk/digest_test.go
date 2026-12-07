package walk_test

import (
	"testing"

	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/walk"
)

func TestBuildDigestAggregatesChangesAndDetectsCrossBoundaryDrift(t *testing.T) {
	commits := []walk.CommitSummary{
		{
			HeadSHA:         "c1",
			Paths:           []string{"payments/RefundService.java", "ledger/LedgerRepo.java"},
			Dimensions:      []review.AssessmentDimension{review.DimBehavior, review.DimContracts},
			ContractChanges: []string{"POST /refunds adds idempotencyKey"},
		},
		{
			HeadSHA:    "c2",
			Paths:      []string{"payments/RefundService.java", "ledger/LedgerRepo.java"},
			Dimensions: []review.AssessmentDimension{review.DimBehavior},
		},
		{
			HeadSHA:    "c3",
			Paths:      []string{"payments/RefundService.java", "ledger/LedgerRepo.java"},
			Dimensions: []review.AssessmentDimension{review.DimRuntime},
		},
	}

	d := walk.BuildDigest("sprint-start", "sprint-end", commits)
	if d.CommitCount != 3 {
		t.Fatalf("expected 3 commits, got %d", d.CommitCount)
	}
	if len(d.HotPaths) == 0 || d.HotPaths[0].Count != 3 {
		t.Fatalf("expected hot path count 3, got %+v", d.HotPaths)
	}
	if d.DimensionCounts[review.DimBehavior] != 2 || len(d.ContractChanges) != 1 {
		t.Fatalf("unexpected dimension/contract counts: %+v", d)
	}
	if len(d.CrossBoundaryWarnings) == 0 {
		t.Fatalf("expected cross-boundary coupling warning for repeated payments+ledger co-changes")
	}
}
