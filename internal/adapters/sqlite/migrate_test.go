package sqlite

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
	_ "modernc.org/sqlite"
)

func TestMigrate(t *testing.T) {
	ctx := context.Background()

	t.Run("wal_consistent", func(t *testing.T) {
		store, path := openStore(t)
		defer store.Close()
		if _, err := store.db.ExecContext(ctx, `PRAGMA wal_autocheckpoint = 0`); err != nil {
			t.Fatal(err)
		}
		sid := engine.SessionID("sess-wal")
		if _, err := store.Commit(ctx, engine.Mutation{
			Session: engine.SessionAggregate{
				ID:    sid,
				State: engine.SessionInReview,
				Graph: review.Graph{SchemaVersion: "1.0", GraphID: review.GraphID("g-wal")},
			},
			ExpectedVersion: 0,
			CommandID:       "cmd-wal",
			PayloadHash:     "hash-wal",
			Result:          engine.CommandResult{CommandID: "cmd-wal", Version: 1},
		}); err != nil {
			t.Fatal(err)
		}
		wal, err := os.Stat(path + "-wal")
		if err != nil || wal.Size() == 0 {
			t.Fatalf("wal = %v size %d", err, walSize(wal))
		}
		mainBytes, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		stalePath := filepath.Join(t.TempDir(), "stale.db")
		if err := os.WriteFile(stalePath, mainBytes, 0o600); err != nil {
			t.Fatal(err)
		}
		if sessionExists(t, stalePath, string(sid)) {
			t.Fatal("main file without WAL already contains the committed session")
		}

		dest := filepath.Join(t.TempDir(), "sessions-backup.db")
		ref, err := store.Backup(ctx, dest)
		if err != nil {
			t.Fatal(err)
		}
		if ref.Path != dest || ref.SchemaVersion < 1 {
			t.Fatalf("backup = %+v", ref)
		}
		if _, err := os.Stat(dest + "-wal"); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("backup wal sidecar = %v", err)
		}
		if !sessionExists(t, dest, string(sid)) {
			t.Fatal("backup missed the session stored in the WAL")
		}
		if got := integrity(t, dest); got != "ok" {
			t.Fatalf("integrity = %q", got)
		}
	})

	t.Run("old_fixture_keeps_history", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "old.db")
		writeOldFixture(t, path)
		store, err := Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		defer store.Close()

		agg, err := store.Load(ctx, "sess-old")
		if err != nil {
			t.Fatal(err)
		}
		if agg.Version != 1 || agg.State != engine.SessionInReview || len(agg.Decisions) != 1 || agg.Decisions[0].NodeID != "n-hist" || agg.Decisions[0].Status != "accepted" {
			t.Fatalf("aggregate = %+v", agg)
		}
		checkpoints, err := store.ListInterrupted(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(checkpoints) != 1 || checkpoints[0].JobID != "job-old" || checkpoints[0].Phase != "review" || checkpoints[0].SessionID != "sess-old" {
			t.Fatalf("checkpoints = %+v", checkpoints)
		}
		var commandID, payloadHash string
		var resultVersion int64
		if err := store.db.QueryRowContext(ctx, `
			SELECT command_id, payload_hash, result_version
			FROM command_results WHERE session_id = ?`, "sess-old",
		).Scan(&commandID, &payloadHash, &resultVersion); err != nil {
			t.Fatal(err)
		}
		if commandID != "cmd-old" || payloadHash != "hash-old" || resultVersion != 1 {
			t.Fatalf("command = %s %s %d", commandID, payloadHash, resultVersion)
		}
		version, err := store.schemaVersion(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if version != budgetSchemaVersion {
			t.Fatalf("schema version = %d", version)
		}
		var budgets int
		if err := store.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM budgets`).Scan(&budgets); err != nil {
			t.Fatal(err)
		}
		if budgets != 0 {
			t.Fatalf("budgets = %d", budgets)
		}
	})

	t.Run("interrupted_migration_restores_backup", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "partial.db")
		writeOldFixture(t, path)
		store, err := New(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		defer store.Close()
		migrationHook = func(context.Context) error {
			return errors.New("migration interrupted")
		}
		t.Cleanup(func() { migrationHook = nil })

		err = store.Migrate(ctx)
		var coded *Error
		if !errors.As(err, &coded) || coded.Code != CodeMigrationInterrupted || coded.SuggestedAction == "" || coded.Unwrap() == nil {
			t.Fatalf("migrate = %v", err)
		}
		version, err := store.schemaVersion(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if version != 1 {
			t.Fatalf("schema version = %d", version)
		}
		var partial int
		err = store.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM migration_partial`).Scan(&partial)
		if !isMissingTable(err) {
			t.Fatalf("partial table err = %v count %d", err, partial)
		}
		agg, err := store.Load(ctx, "sess-old")
		if err != nil {
			t.Fatal(err)
		}
		if len(agg.Decisions) != 1 || agg.Decisions[0].NodeID != "n-hist" {
			t.Fatalf("aggregate = %+v", agg)
		}
		checkpoints, err := store.ListInterrupted(ctx)
		if err != nil || len(checkpoints) != 1 || checkpoints[0].JobID != "job-old" {
			t.Fatalf("checkpoints = %+v %v", checkpoints, err)
		}
	})

	t.Run("downgrade_refuses_newer_database", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "newer.db")
		writeNewerFixture(t, path)
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		store, err := Open(ctx, path)
		if store != nil {
			store.Close()
		}
		var coded *Error
		if !errors.As(err, &coded) || coded.Code != CodeSchemaTooNew || coded.SuggestedAction == "" {
			t.Fatalf("open = %v", err)
		}
		after, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(before, after) {
			t.Fatal("newer database was modified")
		}
		if got := schemaVersionFile(t, path); got != budgetSchemaVersion+1 {
			t.Fatalf("schema version = %d", got)
		}
	})
}

func openStore(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sessions.db")
	store, err := New(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	return store, path
}

func writeOldFixture(t *testing.T, path string) {
	t.Helper()
	db := openRaw(t, path)
	defer db.Close()
	_, err := db.Exec(`
		CREATE TABLE schema_migrations (
			version INTEGER NOT NULL PRIMARY KEY,
			applied_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
		);
		INSERT INTO schema_migrations (version) VALUES (1);
		CREATE TABLE sessions (
			id TEXT NOT NULL PRIMARY KEY,
			version INTEGER NOT NULL,
			state TEXT NOT NULL,
			snapshot_json BLOB NOT NULL,
			graph_json BLOB NOT NULL,
			decisions_json BLOB NOT NULL
		);
		CREATE TABLE command_results (
			session_id TEXT NOT NULL,
			command_id TEXT NOT NULL,
			payload_hash TEXT NOT NULL,
			result_command_id TEXT NOT NULL,
			result_version INTEGER NOT NULL,
			PRIMARY KEY (session_id, command_id)
		);
		CREATE TABLE checkpoints (
			rowid INTEGER NOT NULL PRIMARY KEY AUTOINCREMENT,
			session_id TEXT NOT NULL,
			job_id TEXT NOT NULL,
			phase TEXT NOT NULL
		);
		INSERT INTO sessions (id, version, state, snapshot_json, graph_json, decisions_json)
		VALUES ('sess-old', 1, 'IN_REVIEW', '{}', '{}', '[{"NodeID":"n-hist","Status":"accepted"}]');
		INSERT INTO command_results (session_id, command_id, payload_hash, result_command_id, result_version)
		VALUES ('sess-old', 'cmd-old', 'hash-old', 'cmd-old', 1);
		INSERT INTO checkpoints (session_id, job_id, phase)
		VALUES ('sess-old', 'job-old', 'review');
	`)
	if err != nil {
		t.Fatal(err)
	}
}

func writeNewerFixture(t *testing.T, path string) {
	t.Helper()
	db := openRaw(t, path)
	defer db.Close()
	_, err := db.Exec(`
		CREATE TABLE schema_migrations (
			version INTEGER NOT NULL PRIMARY KEY
		);
		INSERT INTO schema_migrations (version) VALUES (?);
		CREATE TABLE future_only (id INTEGER PRIMARY KEY);
		INSERT INTO future_only (id) VALUES (1);
	`, budgetSchemaVersion+1)
	if err != nil {
		t.Fatal(err)
	}
}

func openRaw(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func sessionExists(t *testing.T, path, id string) bool {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var got string
	err = db.QueryRow(`SELECT id FROM sessions WHERE id = ?`, id).Scan(&got)
	if errors.Is(err, sql.ErrNoRows) {
		return false
	}
	if err != nil {
		t.Fatal(err)
	}
	return got == id
}

func integrity(t *testing.T, path string) string {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var got string
	if err := db.QueryRow(`PRAGMA integrity_check`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	return got
}

func schemaVersionFile(t *testing.T, path string) int {
	t.Helper()
	version, err := readSchemaVersion(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	return version
}

func walSize(info os.FileInfo) int64 {
	if info == nil {
		return 0
	}
	return info.Size()
}
