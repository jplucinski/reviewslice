package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	modernc "modernc.org/sqlite"
)

const (
	// CodeSchemaTooNew means this binary is older than the database.
	CodeSchemaTooNew = "SCHEMA_TOO_NEW"
	// CodeMigrationInterrupted means a schema change stopped and the pre-migration backup was restored.
	CodeMigrationInterrupted = "MIGRATION_INTERRUPTED"
	// CodeBackupFailed means a backup or restore did not finish.
	CodeBackupFailed = "BACKUP_FAILED"

	actionSchemaTooNew      = "upgrade this installation to a build that supports the database before opening it"
	actionMigrationRetry    = "the database was restored from the pre-migration backup; retry the upgrade"
	actionMigrationManual   = "restore the pre-migration backup manually and retry the upgrade"
	actionBackupDestination = "pass a filesystem path for the backup file"
	actionBackupUnused      = "choose a destination path that does not already exist"
	actionBackupDirectory   = "create the destination directory and retry"
	actionBackupSpace       = "free space on the database volume and retry the backup"
	actionRestorePath       = "pass the backup path returned by Backup"
	actionRestoreExists     = "choose an existing backup file and retry the restore"
	actionRestoreBusy       = "close other users of the database and retry the restore"
)

// migrationHook runs after the pre-migration backup and before schema changes.
// A non-nil error aborts the upgrade and restores that backup.
var migrationHook func(context.Context) error

// Error is a storage failure with a stable code and a next action.
type Error struct {
	Code            string
	SuggestedAction string
	err             error
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	msg := e.Code
	if e.err != nil {
		msg += ": " + e.err.Error()
	}
	if e.SuggestedAction != "" {
		msg += ": " + e.SuggestedAction
	}
	return msg
}

func (e *Error) Unwrap() error { return e.err }

// BackupRef identifies one consistent database snapshot.
type BackupRef struct {
	Path          string
	SchemaVersion int
}

// RestoreReport is the database state after a backup is copied back.
type RestoreReport struct {
	SchemaVersion int
	Sessions      int
}

type onlineDB interface {
	NewBackup(dstURI string) (*modernc.Backup, error)
	NewRestore(srcURI string) (*modernc.Backup, error)
}

// Open reads the schema version before New. A newer database is returned unopened.
func Open(ctx context.Context, path string) (*Store, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	version, err := readSchemaVersion(ctx, path)
	if err != nil {
		return nil, err
	}
	if version > budgetSchemaVersion {
		return nil, schemaTooNew(version)
	}
	store, err := New(ctx, path)
	if err != nil {
		return nil, err
	}
	if err := store.Migrate(ctx); err != nil {
		_ = store.Close()
		return nil, err
	}
	return store, nil
}

// Backup copies a consistent snapshot, including frames that are still in the WAL.
func (s *Store) Backup(ctx context.Context, destination string) (BackupRef, error) {
	if err := ctx.Err(); err != nil {
		return BackupRef{}, err
	}
	destination = strings.TrimSpace(destination)
	if destination == "" {
		return BackupRef{}, &Error{Code: CodeBackupFailed, SuggestedAction: actionBackupDestination, err: errors.New("backup destination is required")}
	}
	info, err := os.Stat(filepathDir(destination))
	if err != nil || !info.IsDir() {
		return BackupRef{}, &Error{Code: CodeBackupFailed, SuggestedAction: actionBackupDirectory, err: errors.New("backup directory is missing")}
	}
	if _, err := os.Stat(destination); err == nil {
		return BackupRef{}, &Error{Code: CodeBackupFailed, SuggestedAction: actionBackupUnused, err: errors.New("backup destination exists")}
	} else if !errors.Is(err, os.ErrNotExist) {
		return BackupRef{}, &Error{Code: CodeBackupFailed, SuggestedAction: actionBackupDirectory, err: err}
	}
	version, err := s.schemaVersion(ctx)
	if err != nil {
		return BackupRef{}, err
	}
	if err := copyOnline(ctx, s.db, destination, false); err != nil {
		return BackupRef{}, &Error{Code: CodeBackupFailed, SuggestedAction: actionBackupSpace, err: err}
	}
	return BackupRef{Path: destination, SchemaVersion: version}, nil
}

// Restore replaces the open database with a backup snapshot.
func (s *Store) Restore(ctx context.Context, backup BackupRef) (RestoreReport, error) {
	if err := ctx.Err(); err != nil {
		return RestoreReport{}, err
	}
	if strings.TrimSpace(backup.Path) == "" {
		return RestoreReport{}, &Error{Code: CodeBackupFailed, SuggestedAction: actionRestorePath, err: errors.New("backup path is required")}
	}
	if _, err := os.Stat(backup.Path); err != nil {
		return RestoreReport{}, &Error{Code: CodeBackupFailed, SuggestedAction: actionRestoreExists, err: err}
	}
	if err := copyOnline(ctx, s.db, backup.Path, true); err != nil {
		return RestoreReport{}, &Error{Code: CodeBackupFailed, SuggestedAction: actionRestoreBusy, err: err}
	}
	version, err := s.schemaVersion(ctx)
	if err != nil {
		return RestoreReport{}, err
	}
	sessions, err := s.sessionCount(ctx)
	if err != nil {
		return RestoreReport{}, err
	}
	return RestoreReport{SchemaVersion: version, Sessions: sessions}, nil
}

// Migrate applies pending schema up to the version this binary supports.
// A newer database is refused. A failed change is replaced with the pre-migration backup.
func (s *Store) Migrate(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	version, err := s.schemaVersion(ctx)
	if err != nil {
		return err
	}
	if version > budgetSchemaVersion {
		return schemaTooNew(version)
	}
	pending, err := s.pendingMigration(ctx, version)
	if err != nil {
		return err
	}
	if !pending {
		return nil
	}
	dbPath, err := s.databasePath(ctx)
	if err != nil {
		return err
	}
	backupFile, err := os.CreateTemp(filepathDir(dbPath), "migrate-backup-*.db")
	if err != nil {
		return &Error{Code: CodeBackupFailed, SuggestedAction: actionBackupDirectory, err: err}
	}
	backupPath := backupFile.Name()
	_ = backupFile.Close()
	_ = os.Remove(backupPath)
	ref, err := s.Backup(ctx, backupPath)
	if err != nil {
		return err
	}
	if err := s.applyMigration(ctx, version); err != nil {
		report, rerr := s.Restore(ctx, ref)
		if rerr != nil || report.SchemaVersion != version {
			cause := err
			if rerr != nil {
				cause = errors.Join(err, rerr)
			}
			return &Error{Code: CodeMigrationInterrupted, SuggestedAction: actionMigrationManual, err: cause}
		}
		return &Error{Code: CodeMigrationInterrupted, SuggestedAction: actionMigrationRetry, err: err}
	}
	_ = os.Remove(backupPath)
	return nil
}

func schemaTooNew(version int) error {
	return &Error{
		Code:            CodeSchemaTooNew,
		SuggestedAction: actionSchemaTooNew,
		err:             fmt.Errorf("database schema version %d is newer than supported version %d", version, budgetSchemaVersion),
	}
}

func (s *Store) applyMigration(ctx context.Context, version int) error {
	if migrationHook != nil {
		if err := migrationHook(ctx); err != nil {
			if _, execErr := s.db.ExecContext(ctx, `CREATE TABLE migration_partial (id INTEGER PRIMARY KEY)`); execErr != nil {
				return execErr
			}
			return err
		}
	}
	if version < 1 {
		if err := s.execMigration(ctx, "migrations/001_sessions.sql"); err != nil {
			return err
		}
		if err := s.markVersion(ctx, 1); err != nil {
			return err
		}
		version = 1
	}
	if version < budgetSchemaVersion {
		if err := s.execMigration(ctx, "migrations/002_budget.sql"); err != nil {
			return err
		}
		if err := s.markVersion(ctx, budgetSchemaVersion); err != nil {
			return err
		}
	}
	if err := s.ensureVisitsColumn(ctx); err != nil {
		return err
	}
	return s.ensureFeedbackColumn(ctx)
}

func (s *Store) execMigration(ctx context.Context, name string) error {
	sqlBytes, err := fs.ReadFile(migrationFS, name)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, string(sqlBytes))
	return err
}

func (s *Store) markVersion(ctx context.Context, version int) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO schema_migrations (version) VALUES (?)`, version)
	return err
}

func (s *Store) pendingMigration(ctx context.Context, version int) (bool, error) {
	if version < budgetSchemaVersion {
		return true, nil
	}
	return s.sessionColumnsMissing(ctx)
}

func (s *Store) sessionColumnsMissing(ctx context.Context) (bool, error) {
	names, err := s.columnNames(ctx, "sessions")
	if err != nil {
		return false, err
	}
	_, visits := names["visits_json"]
	_, feedback := names["feedback_json"]
	return !visits || !feedback, nil
}

func (s *Store) columnNames(ctx context.Context, table string) (map[string]struct{}, error) {
	rows, err := s.db.QueryContext(ctx, `PRAGMA table_info(`+table+`)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	names := map[string]struct{}{}
	for rows.Next() {
		var cid, notnull, pk int
		var name, ctype string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return nil, err
		}
		names[name] = struct{}{}
	}
	return names, rows.Err()
}

func (s *Store) schemaVersion(ctx context.Context) (int, error) {
	var version int
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&version)
	if isMissingTable(err) {
		return 0, nil
	}
	return version, err
}

func (s *Store) sessionCount(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sessions`).Scan(&n)
	if isMissingTable(err) {
		return 0, nil
	}
	return n, err
}

func (s *Store) databasePath(ctx context.Context) (string, error) {
	var path string
	err := s.db.QueryRowContext(ctx, `SELECT file FROM pragma_database_list WHERE name = 'main'`).Scan(&path)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(path) == "" {
		return "", errors.New("database path is empty")
	}
	return path, nil
}

func readSchemaVersion(ctx context.Context, path string) (int, error) {
	if strings.TrimSpace(path) == "" {
		return 0, errors.New("database path is required")
	}
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, err
	}
	if info.IsDir() {
		return 0, errors.New("database path is a directory")
	}
	db, err := sql.Open("sqlite", fmt.Sprintf("file:%s?mode=ro", path))
	if err != nil {
		return 0, err
	}
	defer db.Close()
	var version int
	err = db.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&version)
	if isMissingTable(err) {
		return 0, nil
	}
	return version, err
}

func copyOnline(ctx context.Context, db *sql.DB, path string, restore bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	return conn.Raw(func(driverConn any) error {
		api, ok := driverConn.(onlineDB)
		if !ok {
			return errors.New("sqlite connection does not support online backup")
		}
		var bk *modernc.Backup
		uri := fmt.Sprintf("file:%s", path)
		if restore {
			bk, err = api.NewRestore(uri)
		} else {
			bk, err = api.NewBackup(uri)
		}
		if err != nil {
			return err
		}
		defer bk.Finish()
		for {
			if err := ctx.Err(); err != nil {
				return err
			}
			more, err := bk.Step(64)
			if err != nil {
				return err
			}
			if !more {
				return nil
			}
		}
	})
}

func filepathDir(path string) string {
	i := strings.LastIndexAny(path, `/\`)
	if i <= 0 {
		return "."
	}
	return path[:i]
}
