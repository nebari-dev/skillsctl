// Package sqlite provides a SQLite-backed store.Repository.
package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	sqlite "modernc.org/sqlite" // also registers the "sqlite" driver

	"github.com/nebari-dev/skillsctl/backend/internal/store/sqlite/migrations"
	"github.com/nebari-dev/skillsctl/backend/internal/store/sqlstore"
)

// Repository is a SQLite-backed store.Repository implementation.
type Repository = sqlstore.Repository

var dialect = sqlstore.Dialect{
	SkillsTable:   "skills",
	VersionsTable: "skill_versions",
	// The format matches the column defaults in the migrations.
	Now: "strftime('%Y-%m-%dT%H:%M:%fZ', 'now')",
	AnyTag: func(placeholders string) string {
		return "EXISTS (SELECT 1 FROM json_each(tags) WHERE json_each.value IN (" + placeholders + "))"
	},
	IsUniqueViolation: isConstraintViolation,
	Erase:             erase,
}

// erase copies the write-ahead log into the database file and empties it. The
// pages that held the content are overwritten with zeros, because Open sets
// secure_delete.
func erase(ctx context.Context, db *sql.DB) error {
	var busy, logged, copied int
	if err := db.QueryRowContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &logged, &copied); err != nil {
		return err
	}
	if busy != 0 { // SQLite does not report this as an error
		return errors.New("another program is using the database")
	}
	return nil
}

// OpenRepository opens the database at path, runs pending migrations and
// returns a repository that owns the connection.
func OpenRepository(ctx context.Context, path string) (*Repository, error) {
	db, err := Open(path)
	if err != nil {
		return nil, err
	}
	if err := migrations.Run(ctx, db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate sqlite %s: %w", path, err)
	}
	return New(db), nil
}

// New creates a SQLite-backed repository using the given database connection.
// The caller is responsible for running migrations before calling this.
func New(db *sql.DB) *Repository {
	return sqlstore.New(db, dialect)
}

// Open opens a SQLite database at the given path with WAL mode and recommended
// pragmas. Sets MaxOpenConns=1 since SQLite is single-writer. Pings the
// database to verify the connection is usable.
func Open(path string) (*sql.DB, error) {
	dsn := path + "?" + strings.Join([]string{
		"_pragma=journal_mode=WAL",
		"_pragma=busy_timeout=5000",
		"_pragma=foreign_keys=ON",
		"_pragma=synchronous=NORMAL",
		"_pragma=secure_delete=ON", // see erase
	}, "&")
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite %s: %w", path, err)
	}
	db.SetMaxOpenConns(1)

	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping sqlite %s: %w", path, err)
	}

	return db, nil
}

// isConstraintViolation checks if a SQLite error is a PRIMARY KEY or UNIQUE
// constraint violation using the typed error from modernc.org/sqlite.
// SQLITE_CONSTRAINT_PRIMARYKEY = 1555, SQLITE_CONSTRAINT_UNIQUE = 2067.
func isConstraintViolation(err error) bool {
	var sqliteErr *sqlite.Error
	if errors.As(err, &sqliteErr) {
		code := sqliteErr.Code()
		return code == 1555 || code == 2067
	}
	return false
}
