// Package sqlite provides a SQLite-backed store.Repository.
package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"strings"
	"time"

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
	NoWait: func(ctx context.Context, conn *sql.Conn) (func(), error) {
		return setBusyTimeout(ctx, conn, "0")
	},
	Erase: erase,
}

// setBusyTimeout changes how long conn waits for a lock that another program
// holds. SQLite does not stop waiting when the context ends, and every request
// waits for the same connection.
func setBusyTimeout(ctx context.Context, conn *sql.Conn, milliseconds string) (restore func(), err error) {
	ctx = context.WithoutCancel(ctx)
	if _, err := conn.ExecContext(ctx, "PRAGMA busy_timeout="+milliseconds); err != nil {
		return nil, err
	}
	return func() { _, _ = conn.ExecContext(ctx, "PRAGMA busy_timeout="+busyTimeout) }, nil
}

// erase removes content that was set to NULL from the database files. Open sets
// secure_delete, so SQLite overwrites what it frees. Two copies can be left: one
// in the write-ahead log, and stray ones from releases up to 0.3.2, which did
// not set it. The first erase rewrites the whole file because of those. If the
// rewrite fails, or ctx ends it, the content itself is erased anyway.
func erase(ctx context.Context, db *sql.DB) error {
	rewriteCtx := ctx
	ctx = context.WithoutCancel(ctx)
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()

	restore, err := setBusyTimeout(ctx, conn, "1000")
	if err != nil {
		return err
	}
	defer restore()

	var rewritten int // user_version is free for applications to use
	if err := conn.QueryRowContext(ctx, "PRAGMA user_version").Scan(&rewritten); err != nil {
		return err
	}
	var rewriteErr error
	if rewritten == 0 {
		if err := rewrite(rewriteCtx, conn); err != nil {
			rewriteErr = fmt.Errorf("rewrite the database: %w", err)
		}
	}

	var busy, logged, copied int
	if err := conn.QueryRowContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &logged, &copied); err != nil {
		return errors.Join(rewriteErr, err)
	}
	if busy != 0 { // SQLite does not report this as an error
		return errors.Join(rewriteErr, errors.New("another program is using the database"))
	}
	return rewriteErr
}

func rewrite(ctx context.Context, conn *sql.Conn) error {
	var file string
	if err := conn.QueryRowContext(ctx, "SELECT file FROM pragma_database_list WHERE name = 'main'").Scan(&file); err != nil {
		return err
	}
	// VACUUM needs a temporary file. In the container image, only the directory
	// of the database is writable.
	dir := strings.ReplaceAll(filepath.Dir(file), "'", "''")
	if _, err := conn.ExecContext(ctx, "PRAGMA temp_store_directory='"+dir+"'"); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, "VACUUM"); err != nil {
		return err
	}
	_, err := conn.ExecContext(ctx, "PRAGMA user_version=1")
	return err
}

// finishErase erases content that an earlier run could not, because it was
// stopped or another program was using the database.
func finishErase(ctx context.Context, db *sql.DB) error {
	var unpublished bool
	err := db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM skill_versions WHERE unpublished_at IS NOT NULL)").Scan(&unpublished)
	if err != nil || !unpublished {
		return err
	}
	// The server does not answer health checks yet, so do not take long.
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return erase(ctx, db)
}

const busyTimeout = "5000" // milliseconds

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
	if err := finishErase(ctx, db); err != nil {
		log.Printf("old content of unpublished versions remains in the database files for now: %v", err)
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
		"_pragma=busy_timeout=" + busyTimeout,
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
