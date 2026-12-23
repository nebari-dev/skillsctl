package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"

	"github.com/jackc/pgx/v5"
)

// names builds the identifiers used in the database.
type names struct {
	schema, prefix string
}

func (n names) table(name string) string { return n.prefix + name }

func (n names) qualified(name string) string {
	return pgx.Identifier{n.schema, n.table(name)}.Sanitize()
}

// Goose puts its table name into SQL without quoting, so names are limited to
// what is valid unquoted. The prefix limit leaves room for the longest name
// within Postgres's 63 bytes.
var (
	validSchema = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,62}$`)
	validPrefix = regexp.MustCompile(`^([a-z_][a-z0-9_]{0,31})?$`)
)

func checkSchema(schema string) error {
	if !validSchema.MatchString(schema) {
		return fmt.Errorf("invalid schema %q: use up to 63 lowercase letters, digits and underscores, not starting with a digit", schema)
	}
	return nil
}

func checkPrefix(prefix string) error {
	if !validPrefix.MatchString(prefix) {
		return fmt.Errorf("invalid table prefix %q: use up to 32 lowercase letters, digits and underscores, not starting with a digit", prefix)
	}
	return nil
}

// checkUnquoted also rejects key words such as user, which only Postgres knows.
// Categories R and T are the ones that cannot name a schema without quotes.
func checkUnquoted(ctx context.Context, db *sql.DB, schema string) error {
	if err := checkSchema(schema); err != nil {
		return err
	}
	var reserved bool
	if err := db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM pg_get_keywords() WHERE word = $1 AND catcode IN ('R', 'T'))", schema).Scan(&reserved); err != nil {
		return fmt.Errorf("check schema name: %w", err)
	}
	if reserved {
		return fmt.Errorf("invalid schema %q: it is a reserved SQL key word", schema)
	}
	return nil
}

// resolveSchema returns the schema to use, creating the configured one if it
// does not exist.
func resolveSchema(ctx context.Context, db *sql.DB, schema string) (string, error) {
	if schema == "" {
		var current sql.NullString
		if err := db.QueryRowContext(ctx, "SELECT current_schema()").Scan(&current); err != nil {
			return "", fmt.Errorf("find current schema: %w", err)
		}
		if !current.Valid {
			return "", errors.New("the connection has no current schema: configure a schema name")
		}
		return current.String, checkUnquoted(ctx, db, current.String)
	}

	if err := checkUnquoted(ctx, db, schema); err != nil {
		return "", err
	}
	// Look first: CREATE SCHEMA IF NOT EXISTS needs permission to create schemas
	// even when the schema is already there.
	exists := func() (found bool, err error) {
		err = db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM pg_namespace WHERE nspname = $1)", schema).Scan(&found)
		return found, err
	}
	found, err := exists()
	if err != nil {
		return "", fmt.Errorf("look up schema %s: %w", schema, err)
	}
	if found {
		return schema, nil
	}
	if _, err := db.ExecContext(ctx, "CREATE SCHEMA IF NOT EXISTS "+pgx.Identifier{schema}.Sanitize()); err != nil {
		// Another replica may have created it at the same moment.
		if found, lookupErr := exists(); lookupErr == nil && found {
			return schema, nil
		}
		return "", fmt.Errorf("create schema %s: %w", schema, err)
	}
	return schema, nil
}
