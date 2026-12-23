package sqlite

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/nebari-dev/skillsctl/backend/internal/store/sqlite/migrations"
)

// Releases up to 0.3.2 accepted 1.0.0 and v1.0.0 as two versions, and databases
// still have such pairs. Both stay available, and the first one stays latest when
// another version is removed.
func TestSameVersionTwiceFromOlderReleases(t *testing.T) {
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
	publish(t, repo, "1.0.0", "first")
	publish(t, repo, "0.9.0", "older")
	if _, err := db.ExecContext(ctx, `INSERT INTO skill_versions (skill_name, version, published_by, content, published_at)
		VALUES ('demo', 'v1.0.0', 'ann', 'second', '2099-01-01T00:00:00.000Z')`); err != nil {
		t.Fatal(err)
	}
	unpublish(ctx, t, repo, "0.9.0")

	skill, _, err := repo.GetSkill(ctx, "demo")
	if err != nil {
		t.Fatal(err)
	}
	if skill.LatestVersion != "1.0.0" {
		t.Errorf("latest = %q, want 1.0.0", skill.LatestVersion)
	}
	for version, want := range map[string]string{"1.0.0": "first", "v1.0.0": "second"} {
		content, _, err := repo.GetSkillContent(ctx, "demo", version, "")
		if err != nil || string(content) != want {
			t.Errorf("%s = %q, %v, want %q", version, content, err, want)
		}
	}
	publish(t, repo, "1.0.1", "next")
}
