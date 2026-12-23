package seed_test

import (
	"context"
	"testing"

	"github.com/nebari-dev/skillsctl/backend/internal/seed"
	"github.com/nebari-dev/skillsctl/backend/internal/store"
	skillsctlv1 "github.com/nebari-dev/skillsctl/gen/go/skillsctl/v1"
	"github.com/nebari-dev/skillsctl/internal/skillpkg"
	"github.com/nebari-dev/skillsctl/skills"
)

func TestRun(t *testing.T) {
	skills := []seed.Skill{{
		Name:        "skillsctl-usage",
		Description: "guide",
		Tags:        []string{"cli"},
		Content:     []byte("# guide"),
	}}

	tests := []struct {
		name        string
		existing    []*skillsctlv1.Skill
		version     string
		preSeed     bool
		wantVersion string
		wantOutcome seed.Outcome
	}{
		{
			name:        "fresh registry publishes the version",
			version:     "0.2.3",
			wantVersion: "0.2.3",
			wantOutcome: seed.OutcomeSeeded,
		},
		{
			name:        "empty version falls back to 0.0.0",
			version:     "",
			wantVersion: "0.0.0",
			wantOutcome: seed.OutcomeSeeded,
		},
		{
			name:        "rerun at the same version reports already-present",
			version:     "0.2.3",
			preSeed:     true,
			wantVersion: "0.2.3",
			wantOutcome: seed.OutcomeAlreadyPresent,
		},
		{
			name:        "skill owned by another publisher reports not-owner",
			existing:    []*skillsctlv1.Skill{{Name: "skillsctl-usage", Owner: "someone-else", Description: "theirs"}},
			version:     "0.2.3",
			wantVersion: "0.2.3",
			wantOutcome: seed.OutcomeNotOwner,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := store.NewMemory(tt.existing)
			if tt.preSeed {
				if _, err := seed.Run(context.Background(), repo, tt.version, skills); err != nil {
					t.Fatalf("pre-seed: %v", err)
				}
			}

			got, err := seed.Run(context.Background(), repo, tt.version, skills)
			if err != nil {
				t.Fatalf("Run() unexpected error: %v", err)
			}
			if len(got) != 1 {
				t.Fatalf("Run() returned %d results, want 1", len(got))
			}
			if got[0].Name != "skillsctl-usage" {
				t.Errorf("Name = %q, want skillsctl-usage", got[0].Name)
			}
			if got[0].Version != tt.wantVersion {
				t.Errorf("Version = %q, want %q", got[0].Version, tt.wantVersion)
			}
			if got[0].Outcome != tt.wantOutcome {
				t.Errorf("Outcome = %q, want %q", got[0].Outcome, tt.wantOutcome)
			}
		})
	}
}

func TestRun_RecordsDigest(t *testing.T) {
	tests := []struct {
		name    string
		content []byte
	}{
		{name: "markdown skill", content: []byte("# guide")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := store.NewMemory(nil)
			skills := []seed.Skill{{Name: "guide", Description: "guide", Content: tt.content}}
			if _, err := seed.Run(context.Background(), repo, "1.0.0", skills); err != nil {
				t.Fatalf("Run(): %v", err)
			}

			// A pinned install sends the digest, which the store compares.
			_, ver, err := repo.GetSkillContent(context.Background(), "guide", "1.0.0", skillpkg.Digest(tt.content))
			if err != nil {
				t.Fatalf("GetSkillContent with the content digest: %v", err)
			}
			if ver.SizeBytes != int64(len(tt.content)) {
				t.Errorf("SizeBytes = %d, want %d", ver.SizeBytes, len(tt.content))
			}
		})
	}
}

// Seeding writes to the store directly, so it skips the publish-time check.
func TestDefaultSkills_Frontmatter(t *testing.T) {
	content, err := skills.FS.ReadFile("skillsctl-usage.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range seed.DefaultSkills(content) {
		t.Run(s.Name, func(t *testing.T) {
			if err := skillpkg.CheckFrontmatter(s.Content, s.Name); err != nil {
				t.Fatal(err)
			}
			fm, err := skillpkg.ParseFrontmatter(s.Content)
			if err != nil {
				t.Fatal(err)
			}
			if fm.Description != s.Description {
				t.Errorf("registry description %q differs from frontmatter %q", s.Description, fm.Description)
			}
		})
	}
}

// A restart must not bring back a version that an admin removed.
func TestRun_KeepsVersionsUnpublished(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemory(nil)
	skills := []seed.Skill{{Name: "guide", Description: "guide", Content: []byte("# guide")}}
	if _, err := seed.Run(ctx, repo, "1.0.0", skills); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Unpublish(ctx, store.Unpublish{Name: "guide", Version: "1.0.0", Actor: "admin", Admin: true}); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name, version string
		want          seed.Outcome
		wantLatest    string
	}{
		{name: "restart", version: "1.0.0", want: seed.OutcomeAlreadyPresent},
		{name: "next release", version: "1.1.0", want: seed.OutcomeSeeded, wantLatest: "1.1.0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := seed.Run(ctx, repo, tt.version, skills)
			if err != nil {
				t.Fatal(err)
			}
			if got[0].Outcome != tt.want {
				t.Errorf("outcome = %q, want %q", got[0].Outcome, tt.want)
			}
			skill, _, err := repo.GetSkill(ctx, "guide")
			if err != nil {
				t.Fatal(err)
			}
			if skill.LatestVersion != tt.wantLatest {
				t.Errorf("latest = %q, want %q", skill.LatestVersion, tt.wantLatest)
			}
		})
	}
}
