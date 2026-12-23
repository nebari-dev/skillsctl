package sqlite

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/nebari-dev/skillsctl/backend/internal/store/sqlite/migrations"
	"github.com/nebari-dev/skillsctl/backend/internal/store/storetest"
)

func TestCountInstallWhileLocked(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "test.db")
	repo, err := OpenRepository(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = repo.Close() }()
	publish(t, repo, "1.0.0", "content")

	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	other, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = other.Close() }()
	if _, err := other.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	storetest.CheckCountWhileLocked(t, repo, func() {
		if _, err := other.ExecContext(ctx, "ROLLBACK"); err != nil {
			t.Fatal(err)
		}
	})
}

// Counting changes how long the connection waits for locks. Publishing uses the
// same connection, so that must always be undone.
func TestCountInstallRestoresBusyTimeout(t *testing.T) {
	ctx := context.Background()
	db, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if err := migrations.Run(ctx, db); err != nil {
		t.Fatal(err)
	}
	repo := New(db)
	publish(t, repo, "1.0.0", "content")
	ended := 0
	for i := range 400 {
		limited, cancel := context.WithTimeout(ctx, time.Duration(i)*time.Microsecond)
		if repo.CountInstall(limited, "demo") != nil {
			ended++
		}
		cancel()
		if got := pragma(t, db, "busy_timeout"); got != busyTimeout {
			t.Fatalf("busy_timeout = %s after count %d, want %s", got, i, busyTimeout)
		}
	}
	if ended == 0 {
		t.Error("no count was interrupted, so this test proves nothing")
	}
}
