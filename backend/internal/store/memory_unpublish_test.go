package store_test

import (
	"testing"

	"github.com/nebari-dev/skillsctl/backend/internal/store"
	"github.com/nebari-dev/skillsctl/backend/internal/store/storetest"
)

func TestMemoryUnpublish(t *testing.T) {
	storetest.RunUnpublish(t, func(*testing.T) [2]store.Repository {
		m := store.NewMemory(nil)
		return [2]store.Repository{m, m}
	})
}
