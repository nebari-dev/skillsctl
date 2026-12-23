package storetest

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"

	skillsctlv1 "github.com/nebari-dev/skillsctl/gen/go/skillsctl/v1"

	"github.com/nebari-dev/skillsctl/backend/internal/store"
)

// RunUnpublish checks unpublishing. newDB is the same as for Run.
func RunUnpublish(t *testing.T, newDB func(t *testing.T) [2]store.Repository) {
	t.Run("Steps", func(t *testing.T) { testUnpublishSteps(t, newDB) })
	t.Run("EqualVersions", func(t *testing.T) { testUnpublishEqualVersions(t, newDB) })
	t.Run("Record", func(t *testing.T) { testUnpublishRecord(t, newDB) })
	t.Run("Rest", func(t *testing.T) { testUnpublishRest(t, newDB) })
	t.Run("Concurrent", func(t *testing.T) { testConcurrentUnpublish(t, newDB) })
}

// seedDemo publishes three versions of demo as ann. The prerelease is latest.
func seedDemo(t *testing.T, repo store.Repository) {
	t.Helper()
	for _, v := range []string{"1.0.0", "1.1.0", "2.0.0-rc.1"} {
		if err := (publish{name: "demo", version: v, owner: "ann", description: "a demo", tags: []string{"go"}}).to(repo); err != nil {
			t.Fatal(err)
		}
	}
}

func testUnpublishSteps(t *testing.T, newDB func(t *testing.T) [2]store.Repository) {
	remove := func(version string) store.Unpublish {
		return store.Unpublish{Name: "demo", Version: version, Actor: "ann", By: "ann@example.com"}
	}
	// A step publishes a version, or removes one.
	type step struct {
		publish *publish
		remove  store.Unpublish
		wantErr error
	}
	publishAs := func(owner, version string) *publish { return &publish{name: "demo", version: version, owner: owner} }
	removeAll := []step{{remove: remove("1.0.0")}, {remove: remove("2.0.0-rc.1")}, {remove: remove("1.1.0")}}

	tests := []struct {
		name        string
		steps       []step
		wantLatest  string // empty: the skill is not listed
		wantRemoved []string
	}{
		{name: "a version that is not the latest", steps: []step{{remove: remove("1.1.0")}},
			wantLatest: "2.0.0-rc.1", wantRemoved: []string{"1.1.0"}},
		{name: "the latest version", steps: []step{{remove: remove("2.0.0-rc.1")}},
			wantLatest: "1.1.0", wantRemoved: []string{"2.0.0-rc.1"}},
		{name: "a lower version published later does not become latest",
			steps:      []step{{remove: remove("2.0.0-rc.1")}, {publish: publishAs("ann", "1.0.5")}},
			wantLatest: "1.1.0", wantRemoved: []string{"2.0.0-rc.1"}},
		{name: "unless it is the highest left",
			steps:      []step{{remove: remove("2.0.0-rc.1")}, {remove: remove("1.1.0")}, {publish: publishAs("ann", "1.0.5")}},
			wantLatest: "1.0.5", wantRemoved: []string{"1.1.0", "2.0.0-rc.1"}},
		{name: "every version", steps: removeAll,
			wantRemoved: []string{"1.0.0", "1.1.0", "2.0.0-rc.1"}},
		{name: "every version at once", steps: []step{{remove: remove("")}},
			wantRemoved: []string{"1.0.0", "1.1.0", "2.0.0-rc.1"}},
		{name: "every version at once, twice", steps: []step{{remove: remove("")}, {remove: remove(""), wantErr: store.ErrUnpublished}},
			wantRemoved: []string{"1.0.0", "1.1.0", "2.0.0-rc.1"}},
		{name: "every version at once, by another user", steps: []step{{remove: store.Unpublish{Name: "demo", Actor: "bob"}, wantErr: store.ErrPermissionDenied}},
			wantLatest: "2.0.0-rc.1"},
		{name: "every version of a missing skill", steps: []step{{remove: store.Unpublish{Name: "nope", Actor: "ann"}, wantErr: store.ErrNotFound}},
			wantLatest: "2.0.0-rc.1"},
		{name: "the owner brings the skill back", steps: append(removeAll[:3:3], step{publish: publishAs("ann", "0.1.0")}),
			wantLatest: "0.1.0", wantRemoved: []string{"1.0.0", "1.1.0", "2.0.0-rc.1"}},
		{name: "nobody else gets the name", steps: append(removeAll[:3:3], step{publish: publishAs("bob", "0.1.0"), wantErr: store.ErrPermissionDenied}),
			wantRemoved: []string{"1.0.0", "1.1.0", "2.0.0-rc.1"}},
		{name: "a version number cannot be reused",
			steps:      []step{{remove: remove("1.1.0")}, {publish: publishAs("ann", "1.1.0"), wantErr: store.ErrAlreadyExists}},
			wantLatest: "2.0.0-rc.1", wantRemoved: []string{"1.1.0"}},
		{name: "another user", steps: []step{{remove: store.Unpublish{Name: "demo", Version: "1.1.0", Actor: "bob"}, wantErr: store.ErrPermissionDenied}},
			wantLatest: "2.0.0-rc.1"},
		{name: "an admin", steps: []step{{remove: store.Unpublish{Name: "demo", Version: "1.1.0", Actor: "bob", Admin: true}}},
			wantLatest: "2.0.0-rc.1", wantRemoved: []string{"1.1.0"}},
		{name: "a version that is already removed", steps: []step{{remove: remove("1.1.0")}, {remove: remove("1.1.0"), wantErr: store.ErrUnpublished}},
			wantLatest: "2.0.0-rc.1", wantRemoved: []string{"1.1.0"}},
		{name: "a missing version", steps: []step{{remove: remove("9.0.0"), wantErr: store.ErrNotFound}},
			wantLatest: "2.0.0-rc.1"},
		{name: "a missing skill", steps: []step{{remove: store.Unpublish{Name: "nope", Version: "1.0.0", Actor: "ann"}, wantErr: store.ErrNotFound}},
			wantLatest: "2.0.0-rc.1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			repo := newDB(t)[0]
			seedDemo(t, repo)
			for i, s := range tt.steps {
				var err error
				if s.publish != nil {
					err = s.publish.to(repo)
				} else {
					_, err = repo.Unpublish(ctx, s.remove)
				}
				if !errors.Is(err, s.wantErr) {
					t.Fatalf("step %d: error = %v, want %v", i, err, s.wantErr)
				}
			}

			skill, versions, err := repo.GetSkill(ctx, "demo")
			if err != nil {
				t.Fatal(err)
			}
			if skill.LatestVersion != tt.wantLatest {
				t.Errorf("latest = %q, want %q", skill.LatestVersion, tt.wantLatest)
			}
			removed := map[string]bool{}
			for _, v := range versions {
				if v.UnpublishedAt != nil {
					removed[v.Version] = true
				}
			}
			want := map[string]bool{}
			for _, v := range tt.wantRemoved {
				want[v] = true
			}
			if !reflect.DeepEqual(removed, want) {
				t.Errorf("removed versions = %v, want %v", removed, want)
			}

			listed, _, err := repo.ListSkills(ctx, nil, skillsctlv1.SkillSource_SKILL_SOURCE_UNSPECIFIED, 0, "")
			if err != nil {
				t.Fatal(err)
			}
			if got := len(listed) == 1; got != (tt.wantLatest != "") {
				t.Errorf("listed = %v, want %v", got, !got)
			}

			_, latest, err := repo.GetSkillContent(ctx, "demo", "", "")
			if tt.wantLatest != "" {
				if err != nil || latest.Version != tt.wantLatest {
					t.Errorf("latest content = %v, %v, want version %s", latest, err, tt.wantLatest)
				}
				return
			}
			var gone *store.UnpublishedError
			if !errors.As(err, &gone) || gone.Name != "demo" || gone.Version != nil {
				t.Errorf("latest content: error = %#v, want an UnpublishedError without a version", err)
			}
		})
	}
}

func testUnpublishRecord(t *testing.T, newDB func(t *testing.T) [2]store.Repository) {
	ctx := context.Background()
	repo := newDB(t)[0]
	seedDemo(t, repo)
	before, _, err := repo.GetSkill(ctx, "demo")
	if err != nil {
		t.Fatal(err)
	}
	updatedAt := before.UpdatedAt.AsTime()

	time.Sleep(5 * time.Millisecond) // SQLite stores milliseconds
	check := func(t *testing.T, v *skillsctlv1.SkillVersion) {
		t.Helper()
		if v.GetVersion() != "1.1.0" || v.Digest != "sha256:demo1.1.0" || v.Changelog != "changes in 1.1.0" || v.PublishedBy != "ann@example.com" {
			t.Errorf("the record of the version changed: %v", v)
		}
		if v.GetUnpublishedBy() != "boss@example.com" || v.GetUnpublishReason() != "contained a key" {
			t.Errorf("by = %q, reason = %q", v.GetUnpublishedBy(), v.GetUnpublishReason())
		}
		if age := time.Since(v.GetUnpublishedAt().AsTime()); age < -time.Minute || age > time.Minute {
			t.Errorf("unpublished_at = %v, want about now", v.GetUnpublishedAt().AsTime())
		}
	}

	removed, err := repo.Unpublish(ctx, store.Unpublish{Name: "demo", Version: "1.1.0", Actor: "boss", Admin: true, By: "boss@example.com", Reason: "contained a key"})
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 {
		t.Fatalf("returned %d versions, want 1", len(removed))
	}
	check(t, removed[0])

	// The first record stays.
	if _, err := repo.Unpublish(ctx, store.Unpublish{Name: "demo", Version: "1.1.0", Actor: "ann", By: "ann@example.com", Reason: "other"}); !errors.Is(err, store.ErrUnpublished) {
		t.Errorf("second time: error = %v, want ErrUnpublished", err)
	}

	for _, digest := range []string{"", "sha256:demo1.1.0", "sha256:nope"} {
		t.Run("content with digest "+digest, func(t *testing.T) {
			content, _, err := repo.GetSkillContent(ctx, "demo", "1.1.0", digest)
			var gone *store.UnpublishedError
			if content != nil || !errors.As(err, &gone) {
				t.Fatalf("content = %q, error = %v, want an UnpublishedError", content, err)
			}
			check(t, gone.Version)
		})
	}

	after, _, err := repo.GetSkill(ctx, "demo")
	if err != nil {
		t.Fatal(err)
	}
	if !after.UpdatedAt.AsTime().Equal(updatedAt) || after.Description != "a demo" || !reflect.DeepEqual(after.Tags, []string{"go"}) {
		t.Errorf("the skill changed: %v", after)
	}
}

// 1.0.0 and v1.0.0 have the same precedence, so the first one published stays
// latest. Removing another version must not change that.
func testUnpublishEqualVersions(t *testing.T, newDB func(t *testing.T) [2]store.Repository) {
	ctx := context.Background()
	repo := newDB(t)[0]
	for _, v := range []string{"1.0.0", "v1.0.0", "0.9.0"} {
		if err := (publish{name: "demo", version: v, owner: "ann"}).to(repo); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Millisecond) // versions are ordered by time
	}
	if _, err := repo.Unpublish(ctx, store.Unpublish{Name: "demo", Version: "0.9.0", Actor: "ann"}); err != nil {
		t.Fatal(err)
	}
	skill, _, err := repo.GetSkill(ctx, "demo")
	if err != nil {
		t.Fatal(err)
	}
	if skill.LatestVersion != "1.0.0" {
		t.Errorf("latest = %q, want 1.0.0", skill.LatestVersion)
	}
}

// Unpublishing a skill keeps the records of versions that were already removed.
func testUnpublishRest(t *testing.T, newDB func(t *testing.T) [2]store.Repository) {
	ctx := context.Background()
	repo := newDB(t)[0]
	seedDemo(t, repo)
	if err := (publish{name: "other", version: "1.0.0", owner: "ann"}).to(repo); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Unpublish(ctx, store.Unpublish{Name: "demo", Version: "1.1.0", Actor: "ann", Reason: "first"}); err != nil {
		t.Fatal(err)
	}
	removed, err := repo.Unpublish(ctx, store.Unpublish{Name: "demo", Actor: "ann", Reason: "second"})
	if err != nil {
		t.Fatal(err)
	}
	reasons := func(versions []*skillsctlv1.SkillVersion) map[string]string {
		m := map[string]string{}
		for _, v := range versions {
			m[v.Version] = v.UnpublishReason
		}
		return m
	}
	if got, want := reasons(removed), map[string]string{"1.0.0": "second", "2.0.0-rc.1": "second"}; !reflect.DeepEqual(got, want) {
		t.Errorf("returned %v, want %v", got, want)
	}
	_, versions, err := repo.GetSkill(ctx, "demo")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := reasons(versions), map[string]string{"1.0.0": "second", "1.1.0": "first", "2.0.0-rc.1": "second"}; !reflect.DeepEqual(got, want) {
		t.Errorf("records = %v, want %v", got, want)
	}
	for _, v := range []string{"1.0.0", "2.0.0-rc.1"} {
		if _, _, err := repo.GetSkillContent(ctx, "demo", v, ""); !errors.Is(err, store.ErrUnpublished) {
			t.Errorf("content of %s: error = %v, want ErrUnpublished", v, err)
		}
	}
	if _, _, err := repo.GetSkillContent(ctx, "other", "", ""); err != nil {
		t.Errorf("another skill: %v", err)
	}
}

func testConcurrentUnpublish(t *testing.T, newDB func(t *testing.T) [2]store.Repository) {
	// A lost update does not show up in every race.
	for round := range 10 {
		t.Run(fmt.Sprint(round), func(t *testing.T) {
			repos := newDB(t)
			seedDemo(t, repos[0])
			var publishErr, removeErr error
			start := make(chan struct{})
			var wg sync.WaitGroup
			wg.Add(2)
			go func() {
				defer wg.Done()
				<-start
				publishErr = publish{name: "demo", version: "3.0.0", owner: "ann"}.to(repos[0])
			}()
			go func() {
				defer wg.Done()
				<-start
				_, removeErr = repos[1].Unpublish(context.Background(), store.Unpublish{Name: "demo", Version: "2.0.0-rc.1", Actor: "ann"})
			}()
			close(start)
			wg.Wait()
			if publishErr != nil || removeErr != nil {
				t.Fatalf("publish: %v, unpublish: %v", publishErr, removeErr)
			}
			skill, _, err := repos[0].GetSkill(context.Background(), "demo")
			if err != nil {
				t.Fatal(err)
			}
			if skill.LatestVersion != "3.0.0" {
				t.Errorf("latest = %q, want 3.0.0", skill.LatestVersion)
			}
		})
	}
}
