package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

type Store struct {
	db   *sql.DB
	path string
}

func Open(ctx context.Context, path string) (*Store, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("database path is required")
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open SQLite database: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	store := &Store{db: db, path: path}
	if err := store.configure(ctx); err != nil {
		db.Close()
		return nil, err
	}
	if err := store.migrate(ctx); err != nil {
		db.Close()
		return nil, err
	}
	if err := store.Verify(ctx); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := store.ReconcileInterruptedOperations(ctx, time.Now()); err != nil {
		db.Close()
		return nil, err
	}
	return store, nil
}

func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *Store) Ping(ctx context.Context) error {
	if s == nil || s.db == nil {
		return errors.New("database is not open")
	}
	if err := s.db.PingContext(ctx); err != nil {
		return fmt.Errorf("ping SQLite database: %w", err)
	}
	return nil
}

func (s *Store) DB() *sql.DB { return s.db }

// Verify checks both SQLite integrity and the embedded migration ledger. It is
// run at startup so a partially applied or foreign schema fails before the
// service starts accepting requests.
func (s *Store) Verify(ctx context.Context) error {
	if s == nil || s.db == nil {
		return errors.New("database is not open")
	}
	return verifyDatabase(ctx, s.db)
}

// Backup writes a transactionally consistent SQLite backup to a new file,
// verifies it can be reopened, and only then atomically installs it at
// destination. The caller controls the operation bound through ctx.
func (s *Store) Backup(ctx context.Context, destination string) error {
	if s == nil || s.db == nil {
		return errors.New("database is not open")
	}
	if !filepath.IsAbs(destination) {
		return errors.New("backup destination must be absolute")
	}
	parent := filepath.Dir(destination)
	if info, err := os.Stat(parent); err != nil || !info.IsDir() {
		return errors.New("backup destination parent is unavailable")
	}
	if _, err := os.Lstat(destination); err == nil {
		return errors.New("backup destination already exists")
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("inspect backup destination: %w", err)
	}

	temporary, err := os.CreateTemp(parent, ".gitviewer-backup-*.db")
	if err != nil {
		return fmt.Errorf("reserve backup path: %w", err)
	}
	temporaryPath := temporary.Name()
	if closeErr := temporary.Close(); closeErr != nil {
		return fmt.Errorf("close reserved backup path: %w", closeErr)
	}
	if err := os.Remove(temporaryPath); err != nil {
		return fmt.Errorf("prepare backup path: %w", err)
	}
	defer os.Remove(temporaryPath)

	// Run the copy on a dedicated read-only connection rather than the single
	// shared writer connection. VACUUM INTO is permitted on a read-only source
	// and only reads a consistent WAL snapshot, so the live service keeps
	// serving reads and writes instead of stalling for the whole backup.
	source, err := sql.Open("sqlite", "file:"+s.path+"?mode=ro")
	if err != nil {
		return fmt.Errorf("open backup source: %w", err)
	}
	source.SetMaxOpenConns(1)
	if _, err := source.ExecContext(ctx, "PRAGMA busy_timeout = 5000"); err != nil {
		source.Close()
		return fmt.Errorf("configure backup source: %w", err)
	}
	_, backupErr := source.ExecContext(ctx, "VACUUM INTO ?", temporaryPath)
	closeSourceErr := source.Close()
	if backupErr != nil {
		return fmt.Errorf("create SQLite backup: %w", backupErr)
	}
	if closeSourceErr != nil {
		return fmt.Errorf("close backup source: %w", closeSourceErr)
	}
	backupDB, err := sql.Open("sqlite", "file:"+temporaryPath+"?mode=ro")
	if err != nil {
		return fmt.Errorf("reopen SQLite backup: %w", err)
	}
	backupDB.SetMaxOpenConns(1)
	verifyErr := verifyDatabase(ctx, backupDB)
	closeErr := backupDB.Close()
	if verifyErr != nil {
		return fmt.Errorf("verify SQLite backup: %w", verifyErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close SQLite backup: %w", closeErr)
	}
	if err := os.Rename(temporaryPath, destination); err != nil {
		return fmt.Errorf("install SQLite backup: %w", err)
	}
	return nil
}

func (s *Store) configure(ctx context.Context) error {
	statements := []string{
		"PRAGMA foreign_keys = ON",
		"PRAGMA journal_mode = WAL",
		"PRAGMA busy_timeout = 5000",
		"PRAGMA synchronous = NORMAL",
	}
	for _, statement := range statements {
		if _, err := s.db.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("configure SQLite (%s): %w", statement, err)
		}
	}
	return nil
}

func (s *Store) migrate(ctx context.Context) error {
	entries, err := expectedMigrations()
	if err != nil {
		return fmt.Errorf("list embedded migrations: %w", err)
	}
	sort.Strings(entries)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin migration transaction: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			name TEXT PRIMARY KEY,
			applied_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
		)`); err != nil {
		return fmt.Errorf("create migration ledger: %w", err)
	}
	for _, name := range entries {
		var applied int
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM schema_migrations WHERE name = ?", name).Scan(&applied); err != nil {
			return fmt.Errorf("check migration %s: %w", name, err)
		}
		if applied != 0 {
			continue
		}
		contents, err := migrationFiles.ReadFile(name)
		if err != nil {
			return fmt.Errorf("read migration %s: %w", name, err)
		}
		if _, err := tx.ExecContext(ctx, string(contents)); err != nil {
			return fmt.Errorf("apply migration %s: %w", name, err)
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO schema_migrations(name) VALUES (?)", name); err != nil {
			return fmt.Errorf("record migration %s: %w", name, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit migrations: %w", err)
	}
	return nil
}

func expectedMigrations() ([]string, error) {
	entries, err := fs.Glob(migrationFiles, "migrations/*.sql")
	if err != nil {
		return nil, fmt.Errorf("list embedded migrations: %w", err)
	}
	sort.Strings(entries)
	return entries, nil
}

func verifyDatabase(ctx context.Context, db *sql.DB) error {
	var integrity string
	if err := db.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&integrity); err != nil {
		return fmt.Errorf("run SQLite integrity check: %w", err)
	}
	if integrity != "ok" {
		return fmt.Errorf("SQLite integrity check failed: %s", integrity)
	}
	expected, err := expectedMigrations()
	if err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, "SELECT name FROM schema_migrations ORDER BY name")
	if err != nil {
		return fmt.Errorf("read migration ledger: %w", err)
	}
	defer rows.Close()
	var applied []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return fmt.Errorf("scan migration ledger: %w", err)
		}
		applied = append(applied, name)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate migration ledger: %w", err)
	}
	if len(applied) != len(expected) {
		return fmt.Errorf("migration ledger has %d entries, expected %d", len(applied), len(expected))
	}
	for index := range expected {
		if applied[index] != expected[index] {
			return fmt.Errorf("migration ledger mismatch at %d: got %q, expected %q", index, applied[index], expected[index])
		}
	}
	return nil
}
