package sqlite_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/nebari-dev/skillsctl/backend/internal/store"
	sqlitestore "github.com/nebari-dev/skillsctl/backend/internal/store/sqlite"
	"github.com/nebari-dev/skillsctl/backend/internal/store/storetest"
)

func TestConformance(t *testing.T) {
	storetest.Run(t, func(t *testing.T) [2]store.Repository {
		repo, err := sqlitestore.OpenRepository(context.Background(), filepath.Join(t.TempDir(), "test.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = repo.Close() })
		return [2]store.Repository{repo, repo}
	})
}
