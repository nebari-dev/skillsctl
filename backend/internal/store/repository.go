package store

import (
	"context"
	"errors"
	"fmt"

	skillsctlv1 "github.com/nebari-dev/skillsctl/gen/go/skillsctl/v1"
)

// ErrNotFound is returned when a requested skill does not exist.
var ErrNotFound = errors.New("skill not found")

// ErrPaginationNotSupported is returned when a pageToken is provided but
// the implementation does not yet support cursor-based pagination.
var ErrPaginationNotSupported = errors.New("pagination not yet supported")

var ErrAlreadyExists = errors.New("already exists")
var ErrPermissionDenied = errors.New("permission denied")
var ErrDigestMismatch = errors.New("digest mismatch")

// ErrUnpublished matches every UnpublishedError.
var ErrUnpublished = errors.New("unpublished")

// UnpublishedError is returned for content that existed but was unpublished.
type UnpublishedError struct {
	Name string
	// Version is the record of the version. It is nil if the latest version was
	// requested and the skill has none left.
	Version *skillsctlv1.SkillVersion
}

func (e *UnpublishedError) Error() string {
	if e.Version == nil {
		return fmt.Sprintf("every version of %s was unpublished", e.Name)
	}
	return fmt.Sprintf("%s@%s was unpublished", e.Name, e.Version.Version)
}

func (e *UnpublishedError) Is(target error) bool { return target == ErrUnpublished }

// Unpublish says what to unpublish, and who does it.
type Unpublish struct {
	Name       string
	Version    string // empty: every version that is left
	Actor      string // OIDC subject, kept in the record. Must be the owner of the skill, unless Admin is set
	Admin      bool
	By, Reason string // kept in the record
}

// Repository defines the interface for skill persistence.
// This is the data abstraction layer between database implementations and
// application logic. All database access flows through this interface.
//
// Implementations: Memory (dev/test) and sqlstore (production). See the package
// documentation for how a database is chosen.
type Repository interface {
	// ListSkills leaves out skills that have no versions left.
	ListSkills(ctx context.Context, tags []string, sourceFilter skillsctlv1.SkillSource, pageSize int32, pageToken string) ([]*skillsctlv1.Skill, string, error)
	// GetSkill also returns the versions that were unpublished.
	GetSkill(ctx context.Context, name string) (*skillsctlv1.Skill, []*skillsctlv1.SkillVersion, error)
	CreateSkillVersion(ctx context.Context, skill *skillsctlv1.Skill, version *skillsctlv1.SkillVersion, content []byte) error
	GetSkillContent(ctx context.Context, name string, version string, digest string) ([]byte, *skillsctlv1.SkillVersion, error)
	// CountInstall adds one to the install count of a skill.
	CountInstall(ctx context.Context, name string) error
	// Unpublish erases the content of one version, or of all of them, and returns
	// the records of the versions it erased. The version numbers stay taken, and
	// the name stays with its owner.
	Unpublish(ctx context.Context, u Unpublish) ([]*skillsctlv1.SkillVersion, error)
}
