package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
	_ "modernc.org/sqlite"
)

const schemaVersion = 1

// Store persists session aggregates and checkpoints in SQLite (T28).
type Store struct {
	db *sql.DB
}

// New opens path, applies pragmas, runs migrations, and returns a ready store.
func New(ctx context.Context, path string) (*Store, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("database path is required")
	}
	dsn := fmt.Sprintf("file:%s?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)", path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, err
	}
	s := &Store{db: db}
	if err := s.ensureSchema(ctx); err != nil {
		db.Close()
		return nil, err
	}
	if err := s.applyPragmas(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Close releases the database handle.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *Store) applyPragmas(ctx context.Context) error {
	pragmas := []string{
		"PRAGMA foreign_keys = ON",
		"PRAGMA journal_mode = WAL",
		"PRAGMA busy_timeout = 5000",
	}
	for _, p := range pragmas {
		if _, err := s.db.ExecContext(ctx, p); err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
	}
	return nil
}

func (s *Store) ensureSchema(ctx context.Context) error {
	var version int
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&version)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		if isMissingTable(err) {
			version = 0
		} else {
			return err
		}
	}
	if version >= schemaVersion {
		if err := s.ensureVisitsColumn(ctx); err != nil {
			return err
		}
		return s.ensureFeedbackColumn(ctx)
	}
	sqlBytes, err := fs.ReadFile(migrationFS, "migrations/001_sessions.sql")
	if err != nil {
		return err
	}
	if _, err = s.db.ExecContext(ctx, string(sqlBytes)); err != nil {
		return err
	}
	if _, err = s.db.ExecContext(ctx, `INSERT OR IGNORE INTO schema_migrations (version) VALUES (?)`, schemaVersion); err != nil {
		return err
	}
	if err := s.ensureVisitsColumn(ctx); err != nil {
		return err
	}
	return s.ensureFeedbackColumn(ctx)
}

func (s *Store) ensureFeedbackColumn(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, `PRAGMA table_info(sessions)`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var cid, notnull, pk int
		var name, ctype string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return err
		}
		if name == "feedback_json" {
			return rows.Err()
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `ALTER TABLE sessions ADD COLUMN feedback_json BLOB NOT NULL DEFAULT '[]'`)
	return err
}

func isMissingTable(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "no such table")
}

// Commit applies mutation guards and persists state atomically.
func (s *Store) Commit(ctx context.Context, mutation engine.Mutation) (engine.CommandResult, error) {
	if err := ctx.Err(); err != nil {
		return engine.CommandResult{}, err
	}
	id := mutation.Session.ID
	if id == "" {
		return engine.CommandResult{}, errors.New("session id is required")
	}
	if mutation.CommandID == "" {
		return engine.CommandResult{}, errors.New("command id is required")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return engine.CommandResult{}, err
	}
	defer tx.Rollback()

	var payloadHash, resCmdID string
	var resVer int64
	err = tx.QueryRowContext(ctx, `
		SELECT payload_hash, result_command_id, result_version
		FROM command_results
		WHERE session_id = ? AND command_id = ?`,
		string(id), mutation.CommandID,
	).Scan(&payloadHash, &resCmdID, &resVer)
	if err == nil {
		if payloadHash != mutation.PayloadHash {
			return engine.CommandResult{}, engine.ErrIdempotencyConflict
		}
		if err := tx.Commit(); err != nil {
			return engine.CommandResult{}, err
		}
		return engine.CommandResult{CommandID: resCmdID, Version: engine.Version(resVer)}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return engine.CommandResult{}, err
	}

	current, err := loadVersionTx(ctx, tx, id)
	if err != nil {
		return engine.CommandResult{}, err
	}
	if mutation.ExpectedVersion != current {
		return engine.CommandResult{}, engine.ErrVersionConflict
	}

	next := mutation.Session
	next.Version = mutation.Result.Version
	snap, graph, decisions, visits, feedback, err := marshalAggregate(next)
	if err != nil {
		return engine.CommandResult{}, err
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO sessions (id, version, state, snapshot_json, graph_json, decisions_json, visits_json, feedback_json)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			version = excluded.version,
			state = excluded.state,
			snapshot_json = excluded.snapshot_json,
			graph_json = excluded.graph_json,
			decisions_json = excluded.decisions_json,
			visits_json = excluded.visits_json,
			feedback_json = excluded.feedback_json`,
		string(id), int64(next.Version), string(next.State), snap, graph, decisions, visits, feedback,
	)
	if err != nil {
		return engine.CommandResult{}, err
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO command_results (session_id, command_id, payload_hash, result_command_id, result_version)
		VALUES (?, ?, ?, ?, ?)`,
		string(id), mutation.CommandID, mutation.PayloadHash,
		mutation.Result.CommandID, int64(mutation.Result.Version),
	)
	if err != nil {
		return engine.CommandResult{}, err
	}

	if err := tx.Commit(); err != nil {
		return engine.CommandResult{}, err
	}
	return mutation.Result, nil
}

func loadVersionTx(ctx context.Context, tx *sql.Tx, id engine.SessionID) (engine.Version, error) {
	var ver int64
	err := tx.QueryRowContext(ctx, `SELECT version FROM sessions WHERE id = ?`, string(id)).Scan(&ver)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return engine.Version(ver), nil
}

// Load returns the latest aggregate for a session.
func (s *Store) Load(ctx context.Context, id engine.SessionID) (engine.SessionAggregate, error) {
	if err := ctx.Err(); err != nil {
		return engine.SessionAggregate{}, err
	}
	var ver int64
	var state string
	var snap, graph, decisions, visits, feedback []byte
	err := s.db.QueryRowContext(ctx, `
		SELECT version, state, snapshot_json, graph_json, decisions_json, visits_json, feedback_json
		FROM sessions WHERE id = ?`, string(id),
	).Scan(&ver, &state, &snap, &graph, &decisions, &visits, &feedback)
	if errors.Is(err, sql.ErrNoRows) {
		return engine.SessionAggregate{ID: id}, nil
	}
	if err != nil {
		return engine.SessionAggregate{}, err
	}
	agg, err := unmarshalAggregate(id, engine.Version(ver), engine.SessionState(state), snap, graph, decisions, visits, feedback)
	if err != nil {
		return engine.SessionAggregate{}, err
	}
	return agg, nil
}

func (s *Store) ensureVisitsColumn(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, `PRAGMA table_info(sessions)`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var cid, notnull, pk int
		var name, ctype string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return err
		}
		if name == "visits_json" {
			return rows.Err()
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `ALTER TABLE sessions ADD COLUMN visits_json BLOB NOT NULL DEFAULT '[]'`)
	return err
}

func marshalAggregate(agg engine.SessionAggregate) ([]byte, []byte, []byte, []byte, []byte, error) {
	snap, err := json.Marshal(agg.Snapshot)
	if err != nil {
		return nil, nil, nil, nil, nil, err
	}
	graph, err := json.Marshal(agg.Graph)
	if err != nil {
		return nil, nil, nil, nil, nil, err
	}
	decisions, err := json.Marshal(agg.Decisions)
	if err != nil {
		return nil, nil, nil, nil, nil, err
	}
	visits, err := json.Marshal(agg.Visits)
	if err != nil {
		return nil, nil, nil, nil, nil, err
	}
	feedback, err := json.Marshal(agg.Feedback)
	if err != nil {
		return nil, nil, nil, nil, nil, err
	}
	return snap, graph, decisions, visits, feedback, nil
}

func unmarshalAggregate(id engine.SessionID, ver engine.Version, state engine.SessionState, snap, graph, decisions, visits, feedback []byte) (engine.SessionAggregate, error) {
	var snapshot review.SnapshotRef
	var g review.Graph
	var decs []engine.DecisionRecord
	var log []engine.VisitRecord
	var fb []engine.FeedbackRecord
	if err := json.Unmarshal(snap, &snapshot); err != nil {
		return engine.SessionAggregate{}, err
	}
	if err := json.Unmarshal(graph, &g); err != nil {
		return engine.SessionAggregate{}, err
	}
	if err := json.Unmarshal(decisions, &decs); err != nil {
		return engine.SessionAggregate{}, err
	}
	if len(visits) > 0 {
		if err := json.Unmarshal(visits, &log); err != nil {
			return engine.SessionAggregate{}, err
		}
	}
	if len(feedback) > 0 {
		if err := json.Unmarshal(feedback, &fb); err != nil {
			return engine.SessionAggregate{}, err
		}
	}
	return engine.SessionAggregate{
		ID:        id,
		Version:   ver,
		State:     state,
		Snapshot:  snapshot,
		Graph:     g,
		Decisions: decs,
		Visits:    log,
		Feedback:  fb,
	}, nil
}
