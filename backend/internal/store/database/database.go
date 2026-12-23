// Package database opens the server's configured database. It is the only
// package outside store that knows which engines exist.
package database

import (
	"context"

	"github.com/nebari-dev/skillsctl/backend/internal/store/sqlite"
	"github.com/nebari-dev/skillsctl/backend/internal/store/sqlstore"
)

// Config selects and locates the database.
type Config struct {
	// SQLitePath is the SQLite database file. It is created if missing.
	SQLitePath string
}

// String describes the database for logs.
func (c Config) String() string {
	return "sqlite " + c.SQLitePath
}

// Open connects to the configured database and brings its schema up to date.
// The caller must close the returned repository.
func Open(ctx context.Context, cfg Config) (*sqlstore.Repository, error) {
	return sqlite.OpenRepository(ctx, cfg.SQLitePath)
}
