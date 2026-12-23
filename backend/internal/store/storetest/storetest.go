// Package storetest checks the behavior every database backend must share.
package storetest

import (
	"bytes"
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

type publish struct {
	name, version, owner, description string
	tags                              []string
}

func (p publish) to(repo store.Repository) error {
	content := []byte(p.name + "@" + p.version)
	return repo.CreateSkillVersion(context.Background(),
		&skillsctlv1.Skill{Name: p.name, Owner: p.owner, Description: p.description, Tags: p.tags},
		&skillsctlv1.SkillVersion{
			Version: p.version, PublishedBy: p.owner + "@example.com", Changelog: "changes in " + p.version,
			Digest: "sha256:" + p.name + p.version, SizeBytes: int64(len(content)),
		}, content)
}

// Run runs the suite. newRepo must return an empty repository on each call.
func Run(t *testing.T, newRepo func(t *testing.T) store.Repository) {
	seeded := func(t *testing.T, publishes ...publish) store.Repository {
		t.Helper()
		repo := newRepo(t)
		for _, p := range publishes {
			if err := p.to(repo); err != nil {
				t.Fatalf("publish %s@%s: %v", p.name, p.version, err)
			}
		}
		return repo
	}
	t.Run("Publish", func(t *testing.T) { testPublish(t, seeded) })
	t.Run("Metadata", func(t *testing.T) { testMetadata(t, seeded) })
	t.Run("List", func(t *testing.T) { testList(t, seeded) })
	t.Run("Content", func(t *testing.T) { testContent(t, seeded) })
	t.Run("ConcurrentPublish", func(t *testing.T) { testConcurrentPublish(t, seeded) })
}

type seedFunc func(t *testing.T, publishes ...publish) store.Repository

func testPublish(t *testing.T, seeded seedFunc) {
	first := publish{name: "demo", version: "1.2.0", owner: "ann", description: "first", tags: []string{"go", "test"}}
	tests := []struct {
		name       string
		next       publish
		wantErr    error
		wantLatest string
		wantDesc   string
		wantTags   []string
	}{
		{name: "newer version becomes latest", next: publish{name: "demo", version: "1.10.0", owner: "ann", description: "second", tags: []string{"new"}},
			wantLatest: "1.10.0", wantDesc: "second", wantTags: []string{"new"}},
		{name: "older version does not become latest", next: publish{name: "demo", version: "1.1.9", owner: "ann", description: "second"},
			wantLatest: "1.2.0", wantDesc: "second", wantTags: []string{"go", "test"}},
		{name: "prerelease sorts before its release", next: publish{name: "demo", version: "1.2.0-rc.1", owner: "ann"},
			wantLatest: "1.2.0", wantDesc: "first", wantTags: []string{"go", "test"}},
		{name: "existing version is immutable", next: publish{name: "demo", version: "1.2.0", owner: "ann", description: "changed", tags: []string{"changed"}},
			wantErr: store.ErrAlreadyExists, wantLatest: "1.2.0", wantDesc: "first", wantTags: []string{"go", "test"}},
		{name: "another owner is refused", next: publish{name: "demo", version: "2.0.0", owner: "bob", description: "changed", tags: []string{"changed"}},
			wantErr: store.ErrPermissionDenied, wantLatest: "1.2.0", wantDesc: "first", wantTags: []string{"go", "test"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := seeded(t, first)
			if err := tt.next.to(repo); !errors.Is(err, tt.wantErr) {
				t.Fatalf("publish error = %v, want %v", err, tt.wantErr)
			}

			skill, versions, err := repo.GetSkill(context.Background(), "demo")
			if err != nil {
				t.Fatalf("GetSkill: %v", err)
			}
			if skill.LatestVersion != tt.wantLatest {
				t.Errorf("latest = %q, want %q", skill.LatestVersion, tt.wantLatest)
			}
			if skill.Owner != "ann" {
				t.Errorf("owner = %q, want ann", skill.Owner)
			}
			if skill.Description != tt.wantDesc {
				t.Errorf("description = %q, want %q", skill.Description, tt.wantDesc)
			}
			if !reflect.DeepEqual(skill.Tags, tt.wantTags) {
				t.Errorf("tags = %v, want %v", skill.Tags, tt.wantTags)
			}
			wantVersions := 2
			if tt.wantErr != nil {
				wantVersions = 1
			}
			if len(versions) != wantVersions {
				t.Errorf("got %d versions, want %d", len(versions), wantVersions)
			}
		})
	}
}

func testMetadata(t *testing.T, seeded seedFunc) {
	repo := seeded(t, publish{name: "demo", version: "1.0.0", owner: "ann", description: "it's a \"demo\" ✓"})

	if _, _, err := repo.GetSkill(context.Background(), "missing"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("GetSkill(missing) error = %v, want ErrNotFound", err)
	}
	skill, versions, err := repo.GetSkill(context.Background(), "demo")
	if err != nil {
		t.Fatalf("GetSkill: %v", err)
	}
	if skill.Description != "it's a \"demo\" ✓" {
		t.Errorf("description = %q", skill.Description)
	}
	if len(skill.Tags) != 0 {
		t.Errorf("tags = %v, want none", skill.Tags)
	}
	if skill.Source != skillsctlv1.SkillSource_SKILL_SOURCE_INTERNAL {
		t.Errorf("source = %v, want internal", skill.Source)
	}
	if len(versions) != 1 {
		t.Fatalf("got %d versions, want 1", len(versions))
	}
	v := versions[0]
	if v.PublishedBy != "ann@example.com" || v.Changelog != "changes in 1.0.0" || v.Digest != "sha256:demo1.0.0" || v.SizeBytes != 10 || v.Draft {
		t.Errorf("unexpected version metadata: %v", v)
	}
	for name, ts := range map[string]interface{ AsTime() time.Time }{
		"created_at": skill.CreatedAt, "updated_at": skill.UpdatedAt, "published_at": v.PublishedAt,
	} {
		if age := time.Since(ts.AsTime()); age < -time.Minute || age > time.Minute {
			t.Errorf("%s is %v, want about now in UTC", name, ts.AsTime())
		}
	}
}

func testList(t *testing.T, seeded seedFunc) {
	repo := seeded(t,
		publish{name: "one", version: "1.0.0", owner: "ann", tags: []string{"go", "test"}},
		publish{name: "two", version: "1.0.0", owner: "ann", tags: []string{"sql"}},
		publish{name: "three", version: "1.0.0", owner: "bob"},
	)
	tests := []struct {
		name      string
		tags      []string
		source    skillsctlv1.SkillSource
		pageSize  int32
		pageToken string
		want      []string
		wantCount int
		wantErr   error
	}{
		{name: "everything", want: []string{"one", "two", "three"}},
		{name: "one tag", tags: []string{"test"}, want: []string{"one"}},
		{name: "any of several tags", tags: []string{"sql", "go", "none"}, want: []string{"one", "two"}},
		{name: "tags match whole values", tags: []string{"tes"}},
		{name: "tag is not interpreted as SQL", tags: []string{"') OR 1=1 --"}},
		{name: "internal source", source: skillsctlv1.SkillSource_SKILL_SOURCE_INTERNAL, want: []string{"one", "two", "three"}},
		{name: "federated source", source: skillsctlv1.SkillSource_SKILL_SOURCE_FEDERATED},
		{name: "source and tag", source: skillsctlv1.SkillSource_SKILL_SOURCE_INTERNAL, tags: []string{"sql"}, want: []string{"two"}},
		{name: "page size", pageSize: 2, wantCount: 2},
		{name: "page token", pageToken: "x", wantErr: store.ErrPaginationNotSupported},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			skills, _, err := repo.ListSkills(context.Background(), tt.tags, tt.source, tt.pageSize, tt.pageToken)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}
			if tt.wantCount > 0 {
				if len(skills) != tt.wantCount {
					t.Errorf("got %d skills, want %d", len(skills), tt.wantCount)
				}
				return
			}
			got := map[string]bool{}
			for _, s := range skills {
				got[s.Name] = true
			}
			if len(skills) != len(tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
			for _, name := range tt.want {
				if !got[name] {
					t.Errorf("missing %q in %v", name, got)
				}
			}
		})
	}
}

func testContent(t *testing.T, seeded seedFunc) {
	repo := seeded(t,
		publish{name: "demo", version: "2.0.0", owner: "ann"},
		publish{name: "demo", version: "1.0.0", owner: "ann"},
	)
	binary := []byte{0x1f, 0x8b, 0x00, 0xff, 0x00}
	if err := repo.CreateSkillVersion(context.Background(),
		&skillsctlv1.Skill{Name: "binary", Owner: "ann"}, &skillsctlv1.SkillVersion{Version: "1.0.0"}, binary); err != nil {
		t.Fatalf("publish binary content: %v", err)
	}

	tests := []struct {
		name                   string
		skill, version, digest string
		want                   []byte
		wantVersion            string
		wantErr                error
	}{
		{name: "latest", skill: "demo", want: []byte("demo@2.0.0"), wantVersion: "2.0.0"},
		{name: "exact version", skill: "demo", version: "1.0.0", want: []byte("demo@1.0.0"), wantVersion: "1.0.0"},
		{name: "matching digest", skill: "demo", version: "1.0.0", digest: "sha256:demo1.0.0", want: []byte("demo@1.0.0"), wantVersion: "1.0.0"},
		{name: "wrong digest", skill: "demo", version: "1.0.0", digest: "sha256:nope", wantErr: store.ErrDigestMismatch},
		{name: "binary content", skill: "binary", want: binary, wantVersion: "1.0.0"},
		{name: "missing version", skill: "demo", version: "9.0.0", wantErr: store.ErrNotFound},
		{name: "missing skill", skill: "nope", wantErr: store.ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			content, v, err := repo.GetSkillContent(context.Background(), tt.skill, tt.version, tt.digest)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr != nil {
				return
			}
			if !bytes.Equal(content, tt.want) {
				t.Errorf("content = %q, want %q", content, tt.want)
			}
			if v.Version != tt.wantVersion {
				t.Errorf("version = %q, want %q", v.Version, tt.wantVersion)
			}
		})
	}
}

func testConcurrentPublish(t *testing.T, seeded seedFunc) {
	const n = 8
	tests := []struct {
		name string
		next func(i int) publish
		// want counts the results by error, with nil for success.
		want       map[error]int
		wantLatest string
	}{
		{
			name:       "different versions of a new skill",
			next:       func(i int) publish { return publish{name: "race", version: fmt.Sprintf("1.%d.0", i), owner: "ann"} },
			want:       map[error]int{nil: n},
			wantLatest: "1.7.0",
		},
		{
			name:       "the same version",
			next:       func(int) publish { return publish{name: "race", version: "1.0.0", owner: "ann"} },
			want:       map[error]int{nil: 1, store.ErrAlreadyExists: n - 1},
			wantLatest: "1.0.0",
		},
		{
			name:       "a new name claimed by different owners",
			next:       func(i int) publish { return publish{name: "race", version: "1.0.0", owner: fmt.Sprintf("user%d", i)} },
			want:       map[error]int{nil: 1, store.ErrPermissionDenied: n - 1},
			wantLatest: "1.0.0",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := seeded(t)
			errs := make([]error, n)
			start := make(chan struct{})
			var wg sync.WaitGroup
			for i := range n {
				wg.Add(1)
				go func() {
					defer wg.Done()
					<-start
					errs[i] = tt.next(i).to(repo)
				}()
			}
			close(start)
			wg.Wait()

			got := map[error]int{}
			for _, err := range errs {
				switch {
				case err == nil:
					got[nil]++
				case errors.Is(err, store.ErrAlreadyExists):
					got[store.ErrAlreadyExists]++
				case errors.Is(err, store.ErrPermissionDenied):
					got[store.ErrPermissionDenied]++
				default:
					t.Errorf("unexpected error: %v", err)
				}
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("results = %v, want %v", got, tt.want)
			}
			skill, _, err := repo.GetSkill(context.Background(), "race")
			if err != nil {
				t.Fatalf("GetSkill: %v", err)
			}
			if skill.LatestVersion != tt.wantLatest {
				t.Errorf("latest = %q, want %q", skill.LatestVersion, tt.wantLatest)
			}
		})
	}
}
