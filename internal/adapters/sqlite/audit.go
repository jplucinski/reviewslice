package sqlite

import (
	"context"
	"time"

	"github.com/jedrz/changegraph/internal/engine"
)

func (s *Store) ensureAuditsTable(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS post_merge_audits (
	id TEXT PRIMARY KEY,
	head_sha TEXT NOT NULL,
	matched_class TEXT NOT NULL DEFAULT '',
	auditor_id TEXT NOT NULL,
	defect_found INTEGER NOT NULL,
	cause TEXT NOT NULL,
	notes TEXT NOT NULL DEFAULT '',
	recorded_at TEXT NOT NULL
)`)
	return err
}

// SaveAudit persists one validated post-merge audit record.
func (s *Store) SaveAudit(ctx context.Context, rec engine.AuditRecord) error {
	if err := engine.ValidateAuditRecord(rec); err != nil {
		return err
	}
	if err := s.ensureAuditsTable(ctx); err != nil {
		return err
	}
	if rec.RecordedAt.IsZero() {
		rec.RecordedAt = time.Now().UTC()
	}
	defect := 0
	if rec.DefectFound {
		defect = 1
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO post_merge_audits (id, head_sha, matched_class, auditor_id, defect_found, cause, notes, recorded_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		rec.ID, rec.HeadSHA, rec.MatchedClass, rec.AuditorID, defect, string(rec.Cause), rec.Notes, rec.RecordedAt.UTC().Format(time.RFC3339),
	)
	return err
}

// ListAudits returns all persisted post-merge audits in chronological order.
func (s *Store) ListAudits(ctx context.Context) ([]engine.AuditRecord, error) {
	if err := s.ensureAuditsTable(ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id, head_sha, matched_class, auditor_id, defect_found, cause, notes, recorded_at
FROM post_merge_audits
ORDER BY recorded_at ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []engine.AuditRecord
	for rows.Next() {
		var (
			rec    engine.AuditRecord
			defect int
			cause  string
			ts     string
		)
		if err := rows.Scan(&rec.ID, &rec.HeadSHA, &rec.MatchedClass, &rec.AuditorID, &defect, &cause, &rec.Notes, &ts); err != nil {
			return nil, err
		}
		rec.DefectFound = defect != 0
		rec.Cause = engine.EscapeCause(cause)
		if parsed, err := time.Parse(time.RFC3339, ts); err == nil {
			rec.RecordedAt = parsed
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}
