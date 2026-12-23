// Package database opens the server's configured database. It is the only
// package the server uses that knows which engines exist.
package database

import (
	"context"
	"errors"

	"github.com/nebari-dev/skillsctl/backend/internal/store/postgres"
	"github.com/nebari-dev/skillsctl/backend/internal/store/sqlite"
	"github.com/nebari-dev/skillsctl/backend/internal/store/sqlstore"
)

// Config selects and locates the database: PostgreSQL if URL is set, and SQLite
// otherwise.
type Config struct {
	// SQLitePath is the SQLite database file. It is created if missing.
	SQLitePath string
	// URL is the PostgreSQL connection string.
	URL string
	// Schema and TablePrefix place the tables inside the PostgreSQL database.
	Schema, TablePrefix string
}

// String describes the database for logs. It leaves out the URL, which can
// contain a password.
func (c Config) String() string {
	if c.URL != "" {
		return "postgres"
	}
	return "sqlite " + c.SQLitePath
}

// Open connects to the configured database and brings its schema up to date.
// The caller must close the returned repository.
func Open(ctx context.Context, cfg Config) (*sqlstore.Repository, error) {
	if cfg.URL != "" {
		return postgres.OpenRepository(ctx, postgres.Config{
			URL: cfg.URL, Schema: cfg.Schema, TablePrefix: cfg.TablePrefix,
		})
	}
	if cfg.Schema != "" || cfg.TablePrefix != "" {
		// Falling back to SQLite would look like the registry lost its data.
		return nil, errors.New("a database schema or table prefix is set without a PostgreSQL URL")
	}
	return sqlite.OpenRepository(ctx, cfg.SQLitePath)
}
