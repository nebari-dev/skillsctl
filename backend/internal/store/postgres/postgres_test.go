package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"math/rand/v2"
	"net/url"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	skillsctlv1 "github.com/nebari-dev/skillsctl/gen/go/skillsctl/v1"

	"github.com/nebari-dev/skillsctl/backend/internal/store"
	"github.com/nebari-dev/skillsctl/backend/internal/store/storetest"
)

// testURL returns the server to test against. The role must be able to create
// schemas, roles and databases.
func testURL(t *testing.T) string {
	t.Helper()
	u := os.Getenv("SKILLSCTL_TEST_POSTGRES_URL")
	if u == "" {
		t.Skip("SKILLSCTL_TEST_POSTGRES_URL is not set")
	}
	return u
}

func adminDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("pgx", testURL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func mustExec(t *testing.T, db *sql.DB, query string) {
	t.Helper()
	if _, err := db.Exec(query); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

// newSchema returns an unused schema name and drops the schema afterwards.
func newSchema(t *testing.T) string {
	t.Helper()
	schema := fmt.Sprintf("test_%d", rand.Uint64()) //nolint:gosec // only needs to be unique
	db := adminDB(t)
	t.Cleanup(func() { mustExec(t, db, "DROP SCHEMA IF EXISTS "+schema+" CASCADE") })
	return schema
}

func open(t *testing.T, cfg Config) store.Repository {
	t.Helper()
	repo, err := OpenRepository(context.Background(), cfg)
	if err != nil {
		t.Fatalf("OpenRepository: %v", err)
	}
	t.Cleanup(func() { _ = repo.Close() })
	return repo
}

func publishOne(t *testing.T, repo store.Repository, name string) {
	t.Helper()
	err := repo.CreateSkillVersion(context.Background(),
		&skillsctlv1.Skill{Name: name, Owner: "ann"}, &skillsctlv1.SkillVersion{Version: "1.0.0"}, []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
}

func skillNames(t *testing.T, repo store.Repository) []string {
	t.Helper()
	skills, _, err := repo.ListSkills(context.Background(), nil, skillsctlv1.SkillSource_SKILL_SOURCE_UNSPECIFIED, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, s := range skills {
		names = append(names, s.Name)
	}
	return names
}

func withParam(t *testing.T, raw, key, value string) string {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set(key, value)
	u.RawQuery = q.Encode()
	return u.String()
}

func TestConformance(t *testing.T) {
	tests := []struct {
		name, prefix string
		param, value string // a session setting
	}{
		{name: "schema", param: "timezone", value: "UTC"},
		{name: "schema and prefix", prefix: "skillsctl_", param: "timezone", value: "UTC"},
		{name: "session outside UTC", param: "timezone", value: "Asia/Kolkata"},
		{name: "stricter default isolation", param: "default_transaction_isolation", value: "serializable"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			storetest.Run(t, func(t *testing.T) [2]store.Repository {
				cfg := Config{URL: withParam(t, testURL(t), tt.param, tt.value), Schema: newSchema(t), TablePrefix: tt.prefix}
				return [2]store.Repository{open(t, cfg), open(t, cfg)}
			})
		})
	}
}

func TestCountInstallWhileLocked(t *testing.T) {
	ctx := context.Background()
	schema := newSchema(t)
	repo := open(t, Config{URL: testURL(t), Schema: schema})
	publishOne(t, repo, "demo")
	tx, err := adminDB(t).BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT 1 FROM "`+schema+`".skills WHERE name = 'demo' FOR UPDATE`); err != nil { //nolint:gosec // the schema is from the test
		t.Fatal(err)
	}
	storetest.CheckCountWhileLocked(t, repo, func() {
		if err := tx.Rollback(); err != nil {
			t.Fatal(err)
		}
	})
}

// A publish that waited for another one must not record the time it started.
func TestUpdatedAtAfterWaiting(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	schema := newSchema(t)
	repo := open(t, Config{URL: testURL(t), Schema: schema})
	publishOne(t, repo, "demo")

	tx, err := adminDB(t).BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, "SELECT 1 FROM "+schema+".skills WHERE name = 'demo' FOR UPDATE"); err != nil {
		t.Fatal(err)
	}

	published := make(chan error, 1)
	go func() {
		published <- repo.CreateSkillVersion(ctx,
			&skillsctlv1.Skill{Name: "demo", Owner: "ann"}, &skillsctlv1.SkillVersion{Version: "2.0.0"}, []byte("x"))
	}()
	for waiting := false; !waiting; {
		err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM pg_locks WHERE NOT granted AND pg_backend_pid() = ANY (pg_blocking_pids(pid)))").Scan(&waiting)
		if err != nil {
			t.Fatalf("waiting for the publish to block: %v", err)
		}
	}
	var released time.Time
	if err := tx.QueryRowContext(ctx, "SELECT clock_timestamp()").Scan(&released); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := <-published; err != nil {
		t.Fatal(err)
	}
	skill, _, err := repo.GetSkill(ctx, "demo")
	if err != nil {
		t.Fatal(err)
	}
	if got := skill.UpdatedAt.AsTime(); got.Before(released) {
		t.Errorf("updated_at %v is before the lock was released at %v", got, released)
	}
}

func TestKeywordSchemas(t *testing.T) {
	for _, schema := range []string{"user", "order", "default"} {
		t.Run(schema, func(t *testing.T) {
			_, err := OpenRepository(context.Background(), Config{URL: testURL(t), Schema: schema})
			if err == nil || !strings.Contains(err.Error(), "reserved SQL key word") {
				t.Errorf("got %v, want a key word error", err)
			}
		})
	}
}

// These settings and names are unusual but work, so they must not be refused.
func TestUnusualSchemas(t *testing.T) {
	tests := []struct {
		name, schema, quoteAll string
	}{
		{name: "key word that needs no quotes", schema: "values", quoteAll: "off"},
		{name: "server quotes all identifiers", quoteAll: "on"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// A database of its own, because these schema names are not unique.
			db, name := adminDB(t), newSchema(t)
			mustExec(t, db, "CREATE DATABASE "+name)
			t.Cleanup(func() { mustExec(t, db, "DROP DATABASE "+name+" WITH (FORCE)") })
			u, err := url.Parse(withParam(t, testURL(t), "quote_all_identifiers", tt.quoteAll))
			if err != nil {
				t.Fatal(err)
			}
			u.Path = "/" + name
			publishOne(t, open(t, Config{URL: u.String(), Schema: tt.schema}), "demo")
		})
	}
}

// Every object must carry the prefix and live in the schema, or two
// applications sharing a schema collide.
func TestSharedSchema(t *testing.T) {
	schema := newSchema(t)
	one := open(t, Config{URL: testURL(t), Schema: schema, TablePrefix: "one_"})
	two := open(t, Config{URL: testURL(t), Schema: schema, TablePrefix: "two_"})
	publishOne(t, one, "from-one")
	publishOne(t, two, "from-two")

	if got := skillNames(t, one); !reflect.DeepEqual(got, []string{"from-one"}) {
		t.Errorf("one_ lists %v", got)
	}
	if got := skillNames(t, two); !reflect.DeepEqual(got, []string{"from-two"}) {
		t.Errorf("two_ lists %v", got)
	}

	rows, err := adminDB(t).Query(`SELECT c.relname FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace WHERE n.nspname = $1`, schema)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	count := 0
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		count++
		if !strings.HasPrefix(name, "one_") && !strings.HasPrefix(name, "two_") {
			t.Errorf("%s has no prefix", name)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if count == 0 {
		t.Error("found nothing in the schema")
	}
}

func TestSchemaFromSearchPath(t *testing.T) {
	schema := newSchema(t)
	mustExec(t, adminDB(t), "CREATE SCHEMA "+schema)
	publishOne(t, open(t, Config{URL: withParam(t, testURL(t), "search_path", schema)}), "demo")

	if got := skillNames(t, open(t, Config{URL: testURL(t), Schema: schema})); !reflect.DeepEqual(got, []string{"demo"}) {
		t.Errorf("schema from search_path holds %v, want demo", got)
	}
}

// Shared databases often give an application a schema and nothing else.
func TestRoleThatCannotCreateSchemas(t *testing.T) {
	db, schema := adminDB(t), newSchema(t)
	role := schema + "_role"
	mustExec(t, db, "CREATE ROLE "+role+" LOGIN PASSWORD 'pw'")
	t.Cleanup(func() {
		mustExec(t, db, "DROP OWNED BY "+role+" CASCADE")
		mustExec(t, db, "DROP ROLE "+role)
	})
	mustExec(t, db, "CREATE SCHEMA "+schema+" AUTHORIZATION "+role)

	u, err := url.Parse(testURL(t))
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword(role, "pw")
	publishOne(t, open(t, Config{URL: u.String(), Schema: schema}), "demo")

	if _, err := OpenRepository(context.Background(), Config{URL: u.String(), Schema: schema + "_missing"}); err == nil || !strings.Contains(err.Error(), "create schema") {
		t.Errorf("got %v, want a create schema error", err)
	}
}

func TestReplicasStartingTogether(t *testing.T) {
	cfg := Config{URL: testURL(t), Schema: newSchema(t), TablePrefix: "p_"}
	const n = 5
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			repo, err := OpenRepository(context.Background(), cfg)
			if err == nil {
				err = repo.Close()
			}
			errs[i] = err
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("replica %d: %v", i, err)
		}
	}

	// A restart must keep the data.
	publishOne(t, open(t, cfg), "demo")
	if got := skillNames(t, open(t, cfg)); !reflect.DeepEqual(got, []string{"demo"}) {
		t.Errorf("after reopening got %v, want demo", got)
	}
}

func TestOpenRepository_Errors(t *testing.T) {
	const unreachable = "postgres://user:hunter2@127.0.0.1:1/db"
	tests := []struct {
		name    string
		cfg     Config
		wantErr string
	}{
		{name: "malformed URL", cfg: Config{URL: "postgres://user:hunter2@host:notaport/db"}, wantErr: "parse postgres URL"},
		{name: "malformed key=value string", cfg: Config{URL: "host=h password=hunter2 port=x"}, wantErr: "parse postgres URL"},
		{name: "spaces around the equals sign", cfg: Config{URL: "host=h password = hunter2 port=x"}, wantErr: "parse postgres URL"},
		{name: "missing CA file", cfg: Config{URL: "postgres://user:hunter2@host/db?sslmode=verify-full&sslrootcert=/missing/ca.crt"}, wantErr: "/missing/ca.crt"},
		{name: "empty CA file before the password", cfg: Config{URL: "host=h sslmode=verify-full sslrootcert= password=hunter2"}, wantErr: "invalid connection string"},
		{name: "empty key file before the password", cfg: Config{URL: "host=h sslmode=verify-full sslcert=/missing/tls.crt sslkey= password=hunter2"}, wantErr: "invalid connection string"},
		{name: "unreachable server", cfg: Config{URL: unreachable}, wantErr: "connect to postgres"},
		{name: "invalid prefix", cfg: Config{URL: unreachable, TablePrefix: `x"; DROP`}, wantErr: "invalid table prefix"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := OpenRepository(context.Background(), tt.cfg)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("got error %v, want one containing %q", err, tt.wantErr)
			}
			if strings.Contains(err.Error(), "hunter2") {
				t.Errorf("error contains the password: %v", err)
			}
		})
	}
}

func TestNames(t *testing.T) {
	tests := []struct {
		name  string
		value string
		// whether the value is valid as each of the two
		schema, prefix bool
	}{
		{name: "simple", value: "skillsctl_", schema: true, prefix: true},
		{name: "empty", value: "", prefix: true},
		{name: "digits", value: "a1", schema: true, prefix: true},
		{name: "32 characters", value: strings.Repeat("a", 32), schema: true, prefix: true},
		{name: "33 characters", value: strings.Repeat("a", 33), schema: true},
		{name: "64 characters", value: strings.Repeat("a", 64)},
		{name: "leading digit", value: "1a"},
		{name: "upper case", value: "Skills"},
		{name: "hyphen", value: "a-b"},
		{name: "dot", value: "a.b"},
		{name: "quote", value: `a"b`},
		{name: "trailing newline", value: "a\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := checkSchema(tt.value); (err == nil) != tt.schema {
				t.Errorf("checkSchema error = %v, want valid = %v", err, tt.schema)
			}
			if err := checkPrefix(tt.value); (err == nil) != tt.prefix {
				t.Errorf("checkPrefix error = %v, want valid = %v", err, tt.prefix)
			}
		})
	}
	if got, want := (names{schema: "s", prefix: "p_"}).qualified("skills"), (pgx.Identifier{"s", "p_skills"}).Sanitize(); got != want {
		t.Errorf("qualified = %s, want %s", got, want)
	}
}

func TestRebind(t *testing.T) {
	if got, want := rebind("a = ? AND b IN (?,?)"), "a = $1 AND b IN ($2,$3)"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
