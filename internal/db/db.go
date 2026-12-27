package db

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	_ "github.com/mattn/go-sqlite3"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Store manages the SQLite database using one dedicated write connection
// and a small pool of read-only connections so reads and writes stay fast and smooth.
type Store struct {
	path   string
	writer *sql.DB
	reader *sql.DB

	writeMu sync.Mutex // Serializes write transactions cleanly.
}

// Open opens (or creates) a SQLite database at path, applies tuned pragmas,
// and executes pending embedded migrations.
func Open(ctx context.Context, path string) (*Store, error) {
	isMemory := path == ":memory:" || strings.HasPrefix(path, "file::memory:")
	if !isMemory {
		dir := filepath.Dir(path)
		if dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o750); err != nil {
				return nil, fmt.Errorf("create db directory: %w", err)
			}
		}
	}

	var writerDSN, readerDSN string
	if isMemory {
		// Named shared in-memory DB so writer and reader pools share the exact same memory DB in tests.
		if path == ":memory:" {
			writerDSN = "file:armarito_mem?mode=memory&cache=shared&_foreign_keys=ON&_busy_timeout=5000"
			readerDSN = writerDSN
		} else {
			writerDSN = path
			readerDSN = path
		}
	} else {
		escaped := (&url.URL{Path: path}).EscapedPath()
		baseParams := "_journal_mode=WAL&_synchronous=NORMAL&_foreign_keys=ON&_busy_timeout=5000&_cache_size=-4000&_temp_store=MEMORY&_mmap_size=16777216"
		writerDSN = "file:" + escaped + "?" + baseParams + "&_txlock=immediate"
		readerDSN = "file:" + escaped + "?" + baseParams + "&mode=ro&_query_only=ON"
	}

	writer, err := sql.Open("sqlite3", writerDSN)
	if err != nil {
		return nil, fmt.Errorf("open writer db: %w", err)
	}
	writer.SetMaxOpenConns(1)
	writer.SetMaxIdleConns(1)
	writer.SetConnMaxLifetime(0)

	if err := writer.PingContext(ctx); err != nil {
		_ = writer.Close()
		return nil, fmt.Errorf("ping writer db: %w", err)
	}

	s := &Store{
		path:   path,
		writer: writer,
	}

	if err := s.Migrate(ctx); err != nil {
		_ = writer.Close()
		return nil, err
	}

	if isMemory {
		s.reader = writer
	} else {
		reader, err := sql.Open("sqlite3", readerDSN)
		if err != nil {
			_ = writer.Close()
			return nil, fmt.Errorf("open reader db: %w", err)
		}
		conns := runtime.NumCPU()
		if conns < 2 {
			conns = 2
		}
		if conns > 4 {
			conns = 4
		}
		reader.SetMaxOpenConns(conns)
		reader.SetMaxIdleConns(conns)
		reader.SetConnMaxLifetime(0)
		if err := reader.PingContext(ctx); err != nil {
			_ = reader.Close()
			_ = writer.Close()
			return nil, fmt.Errorf("ping reader db: %w", err)
		}
		s.reader = reader
	}

	return s, nil
}

// OpenTest creates a temporary database in tempDir for automated tests.
func OpenTest(ctx context.Context, tempDir string) (*Store, error) {
	return Open(ctx, filepath.Join(tempDir, "armarito-test.db"))
}

// Path returns the configured database path.
func (s *Store) Path() string { return s.path }

// Reader returns the read-only SQL connection pool.
func (s *Store) Reader() *sql.DB { return s.reader }

// Writer returns the single-connection write pool.
func (s *Store) Writer() *sql.DB { return s.writer }

// Close cleanly closes reader and writer connection pools.
func (s *Store) Close() error {
	var firstErr error
	if s.reader != nil && s.reader != s.writer {
		if err := s.reader.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if s.writer != nil {
		if err := s.writer.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// Queryer is satisfied by *sql.DB and *sql.Tx so repository helpers compose seamlessly.
type Queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// WithTx runs fn inside a database write transaction and rolls back on error.
func (s *Store) WithTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}
	return nil
}

// Migrate applies all embedded SQL migrations that have not yet run.
func (s *Store) Migrate(ctx context.Context) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	if _, err := s.writer.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version    TEXT PRIMARY KEY,
			applied_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
		)
	`); err != nil {
		return fmt.Errorf("ensure schema_migrations: %w", err)
	}

	entries, err := fs.ReadDir(migrationsFS, "migrations")
	if err != nil {
		return fmt.Errorf("read migrations dir: %w", err)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })

	applied := make(map[string]bool)
	rows, err := s.writer.QueryContext(ctx, `SELECT version FROM schema_migrations`)
	if err != nil {
		return fmt.Errorf("list applied migrations: %w", err)
	}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			_ = rows.Close()
			return err
		}
		applied[v] = true
	}
	if err := rows.Close(); err != nil {
		return err
	}

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		ver := entry.Name()
		if applied[ver] {
			continue
		}
		raw, err := migrationsFS.ReadFile("migrations/" + ver)
		if err != nil {
			return fmt.Errorf("read migration %s: %w", ver, err)
		}
		tx, err := s.writer.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin migration %s: %w", ver, err)
		}
		if _, err := tx.ExecContext(ctx, string(raw)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("exec migration %s: %w", ver, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations (version) VALUES (?)`, ver); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record migration %s: %w", ver, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %s: %w", ver, err)
		}
	}
	return nil
}

// CheckFTS5 checks that SQLite full-text search support is compiled in.
func (s *Store) CheckFTS5(ctx context.Context) error {
	var ok int
	return s.reader.QueryRowContext(ctx, `SELECT sqlite_compileoption_used('ENABLE_FTS5')`).Scan(&ok)
}
