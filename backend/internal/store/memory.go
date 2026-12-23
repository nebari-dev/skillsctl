package store

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	skillsctlv1 "github.com/nebari-dev/skillsctl/gen/go/skillsctl/v1"
)

type memoryVersion struct {
	meta    *skillsctlv1.SkillVersion
	content []byte
}

// Memory is an in-memory Repository for local development and testing.
type Memory struct {
	mu       sync.Mutex
	skills   []*skillsctlv1.Skill
	versions map[string][]memoryVersion // keyed by skill name
}

var _ Repository = (*Memory)(nil)

// NewMemory creates an in-memory store pre-populated with the given skills.
func NewMemory(skills []*skillsctlv1.Skill) *Memory {
	if skills == nil {
		skills = []*skillsctlv1.Skill{}
	}
	return &Memory{
		skills:   skills,
		versions: make(map[string][]memoryVersion),
	}
}

func (m *Memory) ListSkills(_ context.Context, tags []string, sourceFilter skillsctlv1.SkillSource, _ int32, pageToken string) ([]*skillsctlv1.Skill, string, error) {
	if pageToken != "" {
		return nil, "", ErrPaginationNotSupported
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	var result []*skillsctlv1.Skill
	for _, s := range m.skills {
		if sourceFilter != skillsctlv1.SkillSource_SKILL_SOURCE_UNSPECIFIED && s.Source != sourceFilter {
			continue
		}
		if len(tags) > 0 && !hasAnyTag(s.Tags, tags) {
			continue
		}
		if s.LatestVersion == "" && len(m.versions[s.Name]) > 0 {
			continue // every version was unpublished
		}
		result = append(result, s)
	}
	return result, "", nil
}

func (m *Memory) GetSkill(_ context.Context, name string) (*skillsctlv1.Skill, []*skillsctlv1.SkillVersion, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	for _, s := range m.skills {
		if s.Name == name {
			var vers []*skillsctlv1.SkillVersion
			for _, v := range m.versions[name] {
				vers = append(vers, v.meta)
			}
			return s, vers, nil
		}
	}
	return nil, nil, fmt.Errorf("%w: %s", ErrNotFound, name)
}

func (m *Memory) CreateSkillVersion(_ context.Context, skill *skillsctlv1.Skill, version *skillsctlv1.SkillVersion, content []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Look for an existing skill with this name.
	var existing *skillsctlv1.Skill
	for _, s := range m.skills {
		if s.Name == skill.Name {
			existing = s
			break
		}
	}

	if existing != nil {
		// Owner check.
		if existing.Owner != skill.Owner {
			return fmt.Errorf("%w: not the owner of skill %q", ErrPermissionDenied, skill.Name)
		}

		// Duplicate version check.
		var versions []*skillsctlv1.SkillVersion
		for _, v := range m.versions[skill.Name] {
			versions = append(versions, v.meta)
		}
		if err := CheckNewVersion(skill.Name, version.Version, versions); err != nil {
			return err
		}

		// Update latest_version only if the new version is semver-greater.
		if CompareVersions(version.Version, existing.LatestVersion) > 0 {
			existing.LatestVersion = version.Version
		}
	} else {
		// First publish: create a new skill entry.
		newSkill := &skillsctlv1.Skill{
			Name:          skill.Name,
			Description:   skill.Description,
			Owner:         skill.Owner,
			Tags:          skill.Tags,
			LatestVersion: version.Version,
			Source:        skillsctlv1.SkillSource_SKILL_SOURCE_INTERNAL,
		}
		m.skills = append(m.skills, newSkill)
	}

	m.versions[skill.Name] = append(m.versions[skill.Name], memoryVersion{
		meta:    version,
		content: content,
	})

	return nil
}

func (m *Memory) GetSkillContent(_ context.Context, name string, version string, digest string) ([]byte, *skillsctlv1.SkillVersion, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Find the skill.
	var skill *skillsctlv1.Skill
	for _, s := range m.skills {
		if s.Name == name {
			skill = s
			break
		}
	}
	if skill == nil {
		return nil, nil, fmt.Errorf("%w: %s", ErrNotFound, name)
	}

	// If version is empty, resolve to latest.
	if version == "" {
		if skill.LatestVersion == "" && len(m.versions[name]) > 0 {
			return nil, nil, &UnpublishedError{Name: name}
		}
		version = skill.LatestVersion
	}

	// Find the version.
	for _, v := range m.versions[name] {
		if v.meta.Version == version {
			if v.meta.UnpublishedAt != nil {
				return nil, nil, &UnpublishedError{Name: name, Version: v.meta}
			}
			if v.content == nil {
				return nil, nil, fmt.Errorf("%w: content for %s@%s", ErrNotFound, name, version)
			}
			if digest != "" && v.meta.Digest != digest {
				return nil, nil, fmt.Errorf("%w: expected %s, got %s", ErrDigestMismatch, digest, v.meta.Digest)
			}
			return v.content, v.meta, nil
		}
	}

	return nil, nil, fmt.Errorf("%w: version %s of skill %s", ErrNotFound, version, name)
}

func (m *Memory) Unpublish(_ context.Context, u Unpublish) ([]*skillsctlv1.SkillVersion, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	i := slices.IndexFunc(m.skills, func(s *skillsctlv1.Skill) bool { return s.Name == u.Name })
	if i < 0 {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, u.Name)
	}
	skill := m.skills[i]
	if !u.Admin && skill.Owner != u.Actor {
		return nil, fmt.Errorf("%w: not the owner of skill %q", ErrPermissionDenied, u.Name)
	}

	versions := m.versions[u.Name]
	var erased []*skillsctlv1.SkillVersion
	all := make([]*skillsctlv1.SkillVersion, len(versions))
	for i, v := range versions {
		all[i] = v.meta
		if u.Version != "" && v.meta.Version != u.Version {
			continue
		}
		if v.meta.UnpublishedAt != nil {
			if u.Version != "" {
				return nil, &UnpublishedError{Name: u.Name, Version: v.meta}
			}
			continue
		}
		// Earlier callers can still hold the old record, so change a copy.
		record := proto.CloneOf(v.meta)
		record.UnpublishedAt = timestamppb.Now()
		record.UnpublishedBy = u.By
		record.UnpublishedBySubject = u.Actor
		record.UnpublishReason = u.Reason
		versions[i] = memoryVersion{meta: record}
		all[i] = record
		erased = append(erased, record)
	}
	if len(erased) == 0 {
		if u.Version != "" {
			return nil, fmt.Errorf("%w: version %s of skill %s", ErrNotFound, u.Version, u.Name)
		}
		return nil, &UnpublishedError{Name: u.Name}
	}
	if u.Version == "" || u.Version == skill.LatestVersion {
		skill.LatestVersion = LatestVersion(all)
	}
	return erased, nil
}

func (m *Memory) CountInstall(_ context.Context, name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	for i, s := range m.skills {
		if s.Name == name {
			// Earlier callers can still hold the old record, so change a copy.
			m.skills[i] = proto.CloneOf(s)
			m.skills[i].InstallCount++
			return nil
		}
	}
	return fmt.Errorf("%w: %s", ErrNotFound, name)
}

func hasAnyTag(skillTags, filterTags []string) bool {
	tagSet := make(map[string]struct{}, len(skillTags))
	for _, t := range skillTags {
		tagSet[t] = struct{}{}
	}
	for _, t := range filterTags {
		if _, ok := tagSet[t]; ok {
			return true
		}
	}
	return false
}
