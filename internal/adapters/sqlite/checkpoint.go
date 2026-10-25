package sqlite

import (
	"context"

	"github.com/jedrz/changegraph/internal/engine"
)

// SaveCheckpoint appends a checkpoint for the session.
func (s *Store) SaveCheckpoint(ctx context.Context, id engine.SessionID, checkpoint engine.Checkpoint) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	checkpoint.SessionID = id
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO checkpoints (session_id, job_id, phase)
		VALUES (?, ?, ?)`,
		string(id), checkpoint.JobID, checkpoint.Phase,
	)
	return err
}

// ListInterrupted returns every stored checkpoint.
func (s *Store) ListInterrupted(ctx context.Context) ([]engine.Checkpoint, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT session_id, job_id, phase FROM checkpoints ORDER BY rowid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []engine.Checkpoint
	for rows.Next() {
		var cp engine.Checkpoint
		var sid string
		if err := rows.Scan(&sid, &cp.JobID, &cp.Phase); err != nil {
			return nil, err
		}
		cp.SessionID = engine.SessionID(sid)
		out = append(out, cp)
	}
	return out, rows.Err()
}
