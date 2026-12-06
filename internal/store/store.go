// Package store owns the database: opening it, running the embedded
// migrations, and transactions. Queries are plain SQL in queries/,
// compiled to type-safe Go in db/ by sqlc (run `make generate`).
//
// Only SQLite is supported today. Open switches on the configured
// driver, so another database can be added later as a new case with its
// own migrations and sqlc output, without touching callers.
package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite" // registers the "sqlite" database/sql driver

	"github.com/wet-hands/libretroopers-server/internal/config"
	"github.com/wet-hands/libretroopers-server/internal/store/db"
)

//go:generate go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1 generate -f ../../sqlc.yaml

//go:embed migrations/*.sql
var migrations embed.FS

// Store is an open database with its generated queries.
type Store struct {
	DB *sql.DB
	*db.Queries

	dialect goose.Dialect
}

// Open connects to the configured database. It does not migrate; call
// Migrate before using the store.
func Open(ctx context.Context, cfg config.Database) (*Store, error) {
	switch cfg.Driver {
	case config.DriverSQLite:
		return openSQLite(ctx, cfg.DSN)
	default:
		return nil, fmt.Errorf("unsupported database driver %q", cfg.Driver)
	}
}

func openSQLite(ctx context.Context, path string) (*Store, error) {
	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("create database folder: %w", err)
		}
	}

	q := url.Values{}
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_time_format", "sqlite")
	conn, err := sql.Open("sqlite", "file:"+path+"?"+q.Encode())
	if err != nil {
		return nil, err
	}
	// SQLite allows one writer at a time. A single connection avoids
	// SQLITE_BUSY between our own goroutines; the war tick already
	// serializes war writes, so this costs little for small galaxies.
	conn.SetMaxOpenConns(1)

	if err := conn.PingContext(ctx); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	return &Store{DB: conn, Queries: db.New(conn), dialect: goose.DialectSQLite3}, nil
}

// Close closes the database.
func (s *Store) Close() error {
	return s.DB.Close()
}

// Ping checks the database is reachable.
func (s *Store) Ping(ctx context.Context) error {
	return s.DB.PingContext(ctx)
}

// Migrate brings the schema up to date. It refuses to run against a
// database that a newer server has already migrated past, so a
// downgrade can't silently corrupt data.
func (s *Store) Migrate(ctx context.Context) (applied int, err error) {
	sub, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return 0, err
	}
	p, err := goose.NewProvider(s.dialect, s.DB, sub)
	if err != nil {
		return 0, fmt.Errorf("load migrations: %w", err)
	}

	current, err := p.GetDBVersion(ctx)
	if err != nil {
		return 0, fmt.Errorf("read schema version: %w", err)
	}
	sources := p.ListSources()
	latest := sources[len(sources)-1].Version
	if current > latest {
		return 0, fmt.Errorf("database schema is version %d but this server only knows up to %d: upgrade the server", current, latest)
	}

	results, err := p.Up(ctx)
	if err != nil {
		return 0, fmt.Errorf("migrate: %w", err)
	}
	return len(results), nil
}

// InTx runs fn in a transaction, committing if it returns nil.
func (s *Store) InTx(ctx context.Context, fn func(q *db.Queries) error) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(s.WithTx(tx)); err != nil {
		return errors.Join(err, tx.Rollback())
	}
	return tx.Commit()
}

// Backup writes a consistent copy of the database to path, which must
// not exist yet.
func (s *Store) Backup(ctx context.Context, path string) error {
	switch s.dialect {
	case goose.DialectSQLite3:
		// VACUUM INTO takes a consistent snapshot without stopping writers.
		_, err := s.DB.ExecContext(ctx, "VACUUM INTO ?", path)
		return err
	default:
		return fmt.Errorf("backup not supported for %s", strings.ToLower(string(s.dialect)))
	}
}
