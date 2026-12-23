package sqlite

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

// SQLite does not stop waiting for a lock when the context ends, and every other
// request waits for the same connection.
func TestCountInstallDoesNotWaitLong(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "test.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	repo, err := OpenRepository(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = repo.Close() }()
	publish(t, repo, "1.0.0", "content")

	other, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := repo.CountInstall(ctx, "demo"); err == nil {
		t.Error("want an error while another program is writing")
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("took %v", took)
	}
	if _, err := other.ExecContext(ctx, "ROLLBACK"); err != nil {
		t.Fatal(err)
	}
	if err := other.Close(); err != nil {
		t.Fatal(err)
	}

	counting := New(db)
	if err := counting.CountInstall(ctx, "demo"); err != nil {
		t.Fatal(err)
	}
	if got := pragma(t, db, "busy_timeout"); got != busyTimeout {
		t.Errorf("busy_timeout = %s, want %s", got, busyTimeout)
	}
	_ = db.Close()
	skill, _, err := repo.GetSkill(ctx, "demo")
	if err != nil {
		t.Fatal(err)
	}
	if skill.InstallCount != 1 {
		t.Errorf("installs = %d, want 1", skill.InstallCount)
	}
}
