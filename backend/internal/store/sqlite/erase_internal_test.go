package sqlite

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"

	skillsctlv1 "github.com/nebari-dev/skillsctl/gen/go/skillsctl/v1"

	"github.com/nebari-dev/skillsctl/backend/internal/store"
	"github.com/nebari-dev/skillsctl/backend/internal/store/sqlite/migrations"
	"github.com/nebari-dev/skillsctl/backend/internal/store/sqlstore"
)

func publish(t *testing.T, repo store.Repository, version, content string) {
	t.Helper()
	if err := repo.CreateSkillVersion(context.Background(), &skillsctlv1.Skill{Name: "demo", Owner: "ann"},
		&skillsctlv1.SkillVersion{Version: version}, []byte(content)); err != nil {
		t.Fatal(err)
	}
}

func unpublish(ctx context.Context, t *testing.T, repo store.Repository, version string) {
	t.Helper()
	if _, err := repo.Unpublish(ctx, store.Unpublish{Name: "demo", Version: version, Actor: "ann"}); err != nil {
		t.Fatal(err)
	}
}

// onDisk counts the secrets that are in the database files.
func onDisk(t *testing.T, path string, secrets []string) int {
	t.Helper()
	var data []byte
	for _, file := range []string{path, path + "-wal"} {
		b, err := os.ReadFile(file) //nolint:gosec // a test file
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		data = append(data, b...)
	}
	n := 0
	for _, s := range secrets {
		if bytes.Contains(data, []byte(s)) {
			n++
		}
	}
	return n
}

// Releases up to 0.3.2 did not set secure_delete. SQLite then leaves copies of
// small rows in unused space when it moves them.
func TestUnpublishErasesContentOfOlderReleases(t *testing.T) {
	for _, size := range []int{300, 1500, 4000, 40000} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			ctx := context.Background()
			path := filepath.Join(t.TempDir(), "test.db")
			old, err := sql.Open("sqlite", path+"?_pragma=journal_mode=WAL&_pragma=foreign_keys=ON")
			if err != nil {
				t.Fatal(err)
			}
			old.SetMaxOpenConns(1)
			if err := migrations.Run(ctx, old); err != nil {
				t.Fatal(err)
			}
			var secrets []string
			for i := range 60 {
				random := make([]byte, 16+(size*(i%7+1)/7)/2)
				_, _ = rand.Read(random)
				content := hex.EncodeToString(random)
				secrets = append(secrets, content[:32])
				publish(t, New(old), fmt.Sprintf("1.0.%d", i), content)
			}
			if err := old.Close(); err != nil {
				t.Fatal(err)
			}

			repo, err := OpenRepository(ctx, path)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = repo.Close() }()
			if n := onDisk(t, path, secrets); n != len(secrets) {
				t.Fatalf("%d of %d secrets on disk before, so this test proves nothing", n, len(secrets))
			}
			for i := range secrets {
				unpublish(ctx, t, repo, fmt.Sprintf("1.0.%d", i))
			}
			if n := onDisk(t, path, secrets); n != 0 {
				t.Errorf("%d of %d secrets still on disk", n, len(secrets))
			}
		})
	}
}

// If the server stops before it has erased the content, or another program
// prevents it, the next start does it.
func TestOpenFinishesErasing(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "test.db")
	secrets := []string{"TOPSECRETKEY"}
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := migrations.Run(ctx, db); err != nil {
		t.Fatal(err)
	}
	stopped := dialect
	stopped.Erase = nil
	repo := sqlstore.New(db, stopped)
	publish(t, repo, "1.0.0", strings.Repeat(secrets[0], 2000))
	unpublish(ctx, t, repo, "1.0.0")
	if onDisk(t, path, secrets) == 0 {
		t.Fatal("the secret is not on disk before, so this test proves nothing")
	}

	again, err := OpenRepository(ctx, path) // the first connection is still open, as after a crash
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = again.Close() }()
	defer func() { _ = db.Close() }()
	if onDisk(t, path, secrets) != 0 {
		t.Error("the secret is still on disk after a restart")
	}
}

// A client that disconnects must not leave the content on disk.
func TestEraseIgnoresDisconnect(t *testing.T) {
	ctx, disconnect := context.WithCancel(context.Background())
	defer disconnect()
	db, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if err := migrations.Run(ctx, db); err != nil {
		t.Fatal(err)
	}
	var logged bytes.Buffer
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)
	called := false
	d := dialect
	d.Erase = func(ctx context.Context, db *sql.DB) error {
		called = true
		disconnect()
		return erase(ctx, db)
	}
	repo := sqlstore.New(db, d)
	publish(t, repo, "1.0.0", "content")
	unpublish(ctx, t, repo, "1.0.0")
	if !called || logged.Len() > 0 {
		t.Errorf("called = %v, log = %s", called, logged.String())
	}
}

// Without room for the rewrite, at least the content itself must be erased.
func TestEraseWithoutRewrite(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "test.db")
	secrets := []string{"TOPSECRETKEY"}
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if err := migrations.Run(ctx, db); err != nil {
		t.Fatal(err)
	}
	d := dialect
	d.Erase = nil
	repo := sqlstore.New(db, d)
	publish(t, repo, "1.0.0", strings.Repeat(secrets[0], 2000))
	unpublish(ctx, t, repo, "1.0.0")
	if onDisk(t, path, secrets) == 0 {
		t.Fatal("the secret is not on disk before, so this test proves nothing")
	}

	expired, cancel := context.WithCancel(ctx) // makes the rewrite fail
	cancel()
	if err := erase(expired, db); err == nil {
		t.Error("want an error, because the rewrite failed")
	}
	if onDisk(t, path, secrets) != 0 {
		t.Error("the secret is still on disk")
	}
	if got := pragma(t, db, "user_version"); got != "0" {
		t.Errorf("user_version = %s, so the rewrite would not be tried again", got)
	}
	if got := pragma(t, db, "busy_timeout"); got != busyTimeout {
		t.Errorf("busy_timeout = %s, want %s", got, busyTimeout)
	}
}

func TestEraseRewritesOnce(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "it's here")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	db, err := Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if err := migrations.Run(ctx, db); err != nil {
		t.Fatal(err)
	}
	// A rewrite removes the unused pages that a large version leaves.
	for i, wantUnused := range []bool{false, true} {
		publish(t, New(db), fmt.Sprintf("1.0.%d", i), strings.Repeat("content", 20000))
		unpublish(ctx, t, New(db), fmt.Sprintf("1.0.%d", i))
		if got := pragma(t, db, "freelist_count"); (got != "0") != wantUnused {
			t.Errorf("unpublish %d: %s unused pages, want some = %v", i, got, wantUnused)
		}
	}
	for name, want := range map[string]string{"user_version": "1", "busy_timeout": busyTimeout, "temp_store_directory": dir} {
		if got := pragma(t, db, name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}

func pragma(t *testing.T, db *sql.DB, name string) string {
	t.Helper()
	var value string
	if err := db.QueryRowContext(context.Background(), "PRAGMA "+name).Scan(&value); err != nil {
		t.Fatal(err)
	}
	return value
}
