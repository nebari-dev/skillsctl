package postgres

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"strings"

	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/database"
	"github.com/pressly/goose/v3/lock"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

// migrations lists the migration files in order. The position, starting at 1,
// is the version, so only append.
//
// During a rolling upgrade the previous release keeps running against the new
// tables, so a migration must not break it. The server does not listen until
// migrations finish: before adding a slow one, give the chart a startupProbe, or
// the liveness probe will kill the pod partway through.
var migrations = []string{
	"migrations/001_initial.sql",
	"migrations/002_unpublish.sql",
	"migrations/003_subjects.sql",
}

// migrate runs pending migrations. Goose cannot substitute table names in SQL
// files, so each file runs as a Go migration after replacing them.
func migrate(ctx context.Context, db *sql.DB, n names) error {
	replacer := strings.NewReplacer(
		"{skills}", n.qualified("skills"),
		"{versions}", n.qualified("skill_versions"),
		// Postgres creates an index in the schema of its table.
		"{skills_updated_idx}", n.table("skills_updated_idx"),
	)
	steps := make([]*goose.Migration, len(migrations))
	for i, file := range migrations {
		raw, err := migrationFiles.ReadFile(file)
		if err != nil {
			return err
		}
		statements := replacer.Replace(string(raw))
		steps[i] = goose.NewGoMigration(int64(i+1), &goose.GoFunc{
			RunTx: func(ctx context.Context, tx *sql.Tx) error {
				_, err := tx.ExecContext(ctx, statements)
				return err
			},
		}, nil)
	}

	store, err := database.NewStore(goose.DialectPostgres, n.schema+"."+n.table("goose_db_version"))
	if err != nil {
		return err
	}
	// Replicas can start together. Wait up to two minutes for another one to
	// finish migrating, checking every second.
	locker, err := lock.NewPostgresSessionLocker(lock.WithLockTimeout(1, 120))
	if err != nil {
		return err
	}
	provider, err := goose.NewProvider(goose.DialectCustom, db, nil,
		goose.WithStore(store),
		goose.WithSessionLocker(locker),
		goose.WithGoMigrations(steps...),
		goose.WithDisableGlobalRegistry(true),
	)
	if err != nil {
		return err
	}
	if _, err := provider.Up(ctx); err != nil {
		return fmt.Errorf("schema %s: %w", n.schema, err)
	}
	return nil
}
