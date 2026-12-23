// Package store defines the Repository interface for skill persistence and
// provides the in-memory implementation for development and testing.
//
// The server depends only on this interface. Database code lives in
// sub-packages:
//   - store/database - opens the configured database; the only one main uses
//   - store/sqlstore - the shared implementation on database/sql
//   - store/sqlite   - connection, migrations and dialect for SQLite
//   - store/postgres - connection, migrations and dialect for PostgreSQL
//   - store/storetest - behavior every database backend must pass
package store
