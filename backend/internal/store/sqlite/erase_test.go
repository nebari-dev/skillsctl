package sqlite_test

import (
	"bytes"
	"context"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	skillsctlv1 "github.com/nebari-dev/skillsctl/gen/go/skillsctl/v1"

	"github.com/nebari-dev/skillsctl/backend/internal/store"
	sqlitestore "github.com/nebari-dev/skillsctl/backend/internal/store/sqlite"
)

// Clearing a column leaves the old bytes in the database file unless SQLite is
// told to overwrite them.
func TestUnpublishErasesContent(t *testing.T) {
	const marker = "TOPSECRETKEY"
	tests := []struct {
		name       string
		reader     bool // another program is reading the database
		wantRemain bool
	}{
		{name: "nobody else uses the file"},
		{name: "another program is reading", reader: true, wantRemain: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			path := filepath.Join(t.TempDir(), "test.db")
			repo, err := sqlitestore.OpenRepository(ctx, path)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = repo.Close() }()
			onDisk := func() bool {
				t.Helper()
				for _, file := range []string{path, path + "-wal"} {
					data, err := os.ReadFile(file) //nolint:gosec // a test file
					if err != nil && !os.IsNotExist(err) {
						t.Fatal(err)
					}
					if bytes.Contains(data, []byte(marker)) {
						return true
					}
				}
				return false
			}
			publish := func(version, content string) {
				t.Helper()
				if err := repo.CreateSkillVersion(ctx, &skillsctlv1.Skill{Name: "demo", Owner: "ann"},
					&skillsctlv1.SkillVersion{Version: version}, []byte(content)); err != nil {
					t.Fatal(err)
				}
			}
			unpublish := func(version string) {
				t.Helper()
				if _, err := repo.Unpublish(ctx, store.Unpublish{Name: "demo", Version: version, Actor: "ann"}); err != nil {
					t.Fatal(err)
				}
			}
			publish("1.0.0", strings.Repeat(marker, 2000))
			publish("1.1.0", "harmless")
			if !onDisk() {
				t.Fatal("the marker is not in the database files, so this test proves nothing")
			}

			endRead := func() {}
			if tt.reader {
				other, err := sqlitestore.Open(path)
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = other.Close() }()
				tx, err := other.BeginTx(ctx, nil)
				if err != nil {
					t.Fatal(err)
				}
				var n int
				if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM skills").Scan(&n); err != nil {
					t.Fatal(err)
				}
				endRead = func() { _ = tx.Rollback() }
			}

			var logged bytes.Buffer
			log.SetOutput(&logged)
			defer log.SetOutput(os.Stderr)
			start := time.Now()
			unpublish("1.0.0")
			if took := time.Since(start); took > 3*time.Second {
				t.Errorf("took %v, and every other request waits for it", took)
			}
			if got := onDisk(); got != tt.wantRemain {
				t.Errorf("content still on disk = %v, want %v", got, tt.wantRemain)
			}
			if got := strings.Contains(logged.String(), "old content remains"); got != tt.wantRemain {
				t.Errorf("warned = %v, want %v, log: %s", got, tt.wantRemain, logged.String())
			}

			endRead()
			unpublish("1.1.0") // erases what an earlier one could not
			if onDisk() {
				t.Error("content still on disk after the reader finished")
			}
		})
	}
}
