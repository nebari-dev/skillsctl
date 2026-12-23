// Package postgres provides a PostgreSQL-backed store.Repository.
package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/nebari-dev/skillsctl/backend/internal/store/sqlstore"
)

const (
	connectTimeout  = 15 * time.Second
	maxConns        = 10
	uniqueViolation = "23505" // SQLSTATE
)

// Config locates the database and the names used inside it.
type Config struct {
	// URL is a connection string, as a postgres:// URL or key=value pairs.
	URL string
	// Schema holds every table and is created if it does not exist. If empty,
	// the connection's current schema is used, which is public unless the role
	// or URL sets a search_path.
	Schema string
	// TablePrefix is prepended to every table and index name, so that several
	// applications can share a schema.
	TablePrefix string
}

// OpenRepository connects, runs pending migrations and returns a repository
// that owns the connection pool.
func OpenRepository(ctx context.Context, cfg Config) (*sqlstore.Repository, error) {
	if err := checkPrefix(cfg.TablePrefix); err != nil {
		return nil, err
	}
	connCfg, err := pgx.ParseConfig(cfg.URL)
	if err != nil {
		// A certificate file named in the URL could not be read. With an empty
		// "sslrootcert= password=x", pgx takes the next setting as the path.
		var fileErr *fs.PathError
		if errors.As(err, &fileErr) && !strings.Contains(fileErr.Path, "=") {
			return nil, fmt.Errorf("parse postgres URL: %w", fileErr)
		}
		// The pgx error quotes the string and can miss the password in it.
		return nil, errors.New("parse postgres URL: invalid connection string or TLS settings")
	}

	db := stdlib.OpenDB(*connCfg)
	db.SetMaxOpenConns(maxConns)
	db.SetMaxIdleConns(maxConns)
	// Replace connections now and then, so a failover or DNS change is noticed.
	db.SetConnMaxLifetime(30 * time.Minute)
	db.SetConnMaxIdleTime(5 * time.Minute)

	repo, err := setUp(ctx, db, cfg)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return repo, nil
}

func setUp(ctx context.Context, db *sql.DB, cfg Config) (*sqlstore.Repository, error) {
	connectCtx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	if err := db.PingContext(connectCtx); err != nil {
		return nil, fmt.Errorf("connect to postgres: %w", err)
	}
	schema, err := resolveSchema(connectCtx, db, cfg.Schema)
	if err != nil {
		return nil, err
	}
	n := names{schema: schema, prefix: cfg.TablePrefix}
	if err := migrate(ctx, db, n); err != nil {
		return nil, fmt.Errorf("migrate postgres: %w", err)
	}
	return sqlstore.New(db, dialect(n)), nil
}

func dialect(n names) sqlstore.Dialect {
	return sqlstore.Dialect{
		SkillsTable:   n.qualified("skills"),
		VersionsTable: n.qualified("skill_versions"),
		// now() is when the transaction began, which can be before it waited
		// for another publish to finish.
		Now:     "clock_timestamp()",
		LockRow: " FOR UPDATE",
		// The database or role can have another default.
		Isolation: sql.LevelReadCommitted,
		Rebind:    rebind,
		AnyTag: func(placeholders string) string {
			return "EXISTS (SELECT 1 FROM jsonb_array_elements_text(tags) AS tag WHERE tag IN (" + placeholders + "))"
		},
		IsUniqueViolation: func(err error) bool {
			var pgErr *pgconn.PgError
			return errors.As(err, &pgErr) && pgErr.Code == uniqueViolation
		},
	}
}

// rebind replaces each ? with $1, $2 and so on. The queries in sqlstore contain
// no other question marks.
func rebind(query string) string {
	var b strings.Builder
	n := 0
	for _, c := range query {
		if c != '?' {
			b.WriteRune(c)
			continue
		}
		n++
		b.WriteString("$" + strconv.Itoa(n))
	}
	return b.String()
}
