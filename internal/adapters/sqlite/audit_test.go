package sqlite_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/jedrz/changegraph/internal/adapters/sqlite"
	"github.com/jedrz/changegraph/internal/engine"
)

func TestStoreSaveAndListAudits(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.New(ctx, filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatalf("sqlite.New: %v", err)
	}
	defer store.Close()

	rec := engine.AuditRecord{
		ID:           "aud-1",
		HeadSHA:      "abc123",
		MatchedClass: "refund_lib_swap",
		AuditorID:    "human:jane",
		DefectFound:  true,
		Cause:        engine.CauseInadequateCheck,
		Notes:        "property generator missed negative fee",
		RecordedAt:   time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC),
	}
	if err := store.SaveAudit(ctx, rec); err != nil {
		t.Fatalf("SaveAudit: %v", err)
	}

	got, err := store.ListAudits(ctx)
	if err != nil {
		t.Fatalf("ListAudits: %v", err)
	}
	if len(got) != 1 || got[0].ID != "aud-1" || got[0].Cause != engine.CauseInadequateCheck || !got[0].DefectFound {
		t.Fatalf("unexpected audits: %+v", got)
	}
}
