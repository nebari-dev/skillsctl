package registry

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"
	"unicode/utf8"

	"connectrpc.com/connect"
	skillsctlv1 "github.com/nebari-dev/skillsctl/gen/go/skillsctl/v1"
	"github.com/nebari-dev/skillsctl/gen/go/skillsctl/v1/skillsctlv1connect"

	"github.com/nebari-dev/skillsctl/backend/internal/auth"
	"github.com/nebari-dev/skillsctl/backend/internal/store"
	"github.com/nebari-dev/skillsctl/internal/skillpkg"
)

// Service implements the RegistryService ConnectRPC handler.
type Service struct {
	store      store.Repository
	limits     skillpkg.Limits
	adminGroup string
}

// Option is a functional option for configuring a Service.
type Option func(*Service)

// WithLimits sets the resource limits used when validating tarball publishes.
func WithLimits(l skillpkg.Limits) Option {
	return func(s *Service) { s.limits = l }
}

// WithAdminGroup sets the group whose members may unpublish any skill. Without
// it, nobody is an admin.
func WithAdminGroup(group string) Option {
	return func(s *Service) { s.adminGroup = group }
}

var _ skillsctlv1connect.RegistryServiceHandler = (*Service)(nil)

// NewService creates a RegistryService backed by the given store.
func NewService(repo store.Repository, opts ...Option) *Service {
	s := &Service{store: repo, limits: skillpkg.DefaultLimits()}
	for _, o := range opts {
		o(s)
	}
	return s
}

// internalError logs err and hides it from the client, because it can contain
// details about the database.
func internalError(action string, err error) error {
	// Both can contain text from the client, so they are quoted and cut off.
	log.Printf("%.200s: %.500q", action, err.Error())
	return connect.NewError(connect.CodeInternal, errors.New("internal error, see the server log"))
}

func (s *Service) ListSkills(ctx context.Context, req *connect.Request[skillsctlv1.ListSkillsRequest]) (*connect.Response[skillsctlv1.ListSkillsResponse], error) {
	skills, nextToken, err := s.store.ListSkills(ctx, req.Msg.Tags, req.Msg.SourceFilter, req.Msg.PageSize, req.Msg.PageToken)
	if err != nil {
		if errors.Is(err, store.ErrPaginationNotSupported) {
			return nil, connect.NewError(connect.CodeUnimplemented, err)
		}
		return nil, internalError("list skills", err)
	}
	return connect.NewResponse(&skillsctlv1.ListSkillsResponse{
		Skills:        skills,
		NextPageToken: nextToken,
	}), nil
}

func (s *Service) GetSkill(ctx context.Context, req *connect.Request[skillsctlv1.GetSkillRequest]) (*connect.Response[skillsctlv1.GetSkillResponse], error) {
	skill, versions, err := s.store.GetSkill(ctx, req.Msg.Name)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, err)
		}
		return nil, internalError(fmt.Sprintf("get skill %q", req.Msg.Name), err)
	}
	resp := &skillsctlv1.GetSkillResponse{Skill: skill}
	for _, v := range versions {
		if v.UnpublishedAt != nil {
			resp.UnpublishedVersions = append(resp.UnpublishedVersions, v)
		} else {
			resp.Versions = append(resp.Versions, v)
		}
	}
	return connect.NewResponse(resp), nil
}

func (s *Service) PublishSkill(ctx context.Context, req *connect.Request[skillsctlv1.PublishSkillRequest]) (*connect.Response[skillsctlv1.PublishSkillResponse], error) {
	claims, ok := auth.ClaimsFromContext(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("authentication required to publish"))
	}

	msg := req.Msg
	if err := validatePublishRequest(msg.Name, msg.Version, msg.Description, msg.Tags, msg.Content); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	// PostgreSQL cannot store NUL in text. Names, versions and tags never have it.
	if strings.ContainsRune(msg.Description+msg.Changelog, 0) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("description and changelog cannot contain NUL characters"))
	}
	for _, field := range []struct{ name, text string }{{"description", msg.Description}, {"changelog", msg.Changelog}} {
		if i := strings.IndexFunc(field.text, isControl); i >= 0 {
			r, _ := utf8.DecodeRuneInString(field.text[i:])
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("%s contains the control character %U", field.name, r))
		}
	}

	if skillpkg.IsTarball(msg.Content) {
		if err := skillpkg.Validate(msg.Content, s.limits); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
	} else if limit := s.limits.MaxFileBytes; limit > 0 && int64(len(msg.Content)) > limit {
		// Content that is not a tarball is a single SKILL.md.
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("SKILL.md is %d bytes, the limit is %d", len(msg.Content), limit))
	}
	if err := skillpkg.CheckFrontmatter(msg.Content, msg.Name); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}

	digest := skillpkg.Digest(msg.Content)

	skill := &skillsctlv1.Skill{
		Name:        msg.Name,
		Description: msg.Description,
		Owner:       claims.Subject,
		Tags:        msg.Tags,
		Source:      skillsctlv1.SkillSource_SKILL_SOURCE_INTERNAL,
	}

	ver := &skillsctlv1.SkillVersion{
		Version:     msg.Version,
		PublishedBy: claims.DisplayName(),
		Changelog:   msg.Changelog,
		Digest:      digest,
		SizeBytes:   int64(len(msg.Content)),

		PublishedBySubject: claims.Subject,
	}

	if err := s.store.CreateSkillVersion(ctx, skill, ver, msg.Content); err != nil {
		if errors.Is(err, store.ErrAlreadyExists) {
			return nil, connect.NewError(connect.CodeAlreadyExists, err)
		}
		if errors.Is(err, store.ErrPermissionDenied) {
			return nil, connect.NewError(connect.CodePermissionDenied, err)
		}
		return nil, internalError(fmt.Sprintf("publish %q", msg.Name), err)
	}

	// Re-fetch to get authoritative state (timestamps, install_count, etc.)
	updatedSkill, versions, err := s.store.GetSkill(ctx, msg.Name)
	if err != nil {
		return nil, internalError(fmt.Sprintf("get skill %q after publishing", msg.Name), err)
	}

	// Find the just-published version from the re-fetched list so the response
	// includes any server-set fields (e.g. published_at).
	var publishedVer *skillsctlv1.SkillVersion
	for _, v := range versions {
		if v.Version == msg.Version {
			publishedVer = v
			break
		}
	}
	if publishedVer == nil {
		// Fallback to the locally-built version if re-fetch somehow missed it.
		publishedVer = ver
	}

	return connect.NewResponse(&skillsctlv1.PublishSkillResponse{
		Skill:   updatedSkill,
		Version: publishedVer,
	}), nil
}

func (s *Service) UnpublishSkill(ctx context.Context, req *connect.Request[skillsctlv1.UnpublishSkillRequest]) (*connect.Response[skillsctlv1.UnpublishSkillResponse], error) {
	claims, ok := auth.ClaimsFromContext(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("authentication required to unpublish"))
	}

	msg := req.Msg
	if err := validateUnpublishRequest(msg.Name, msg.Version, msg.AllVersions, msg.Reason); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}

	versions, err := s.store.Unpublish(ctx, store.Unpublish{
		Name:    msg.Name,
		Version: msg.Version,
		Actor:   claims.Subject,
		Admin:   auth.IsAdmin(s.adminGroup, claims),
		By:      claims.DisplayName(),
		Reason:  msg.Reason,
	})
	if err != nil {
		if gone := (*store.UnpublishedError)(nil); errors.As(err, &gone) {
			return nil, unpublishedError(gone)
		}
		if errors.Is(err, store.ErrNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, err)
		}
		if errors.Is(err, store.ErrPermissionDenied) {
			return nil, connect.NewError(connect.CodePermissionDenied, err)
		}
		return nil, internalError(fmt.Sprintf("unpublish %q", msg.Name), err)
	}
	return connect.NewResponse(&skillsctlv1.UnpublishSkillResponse{Unpublished: versions}), nil
}

// unpublishedError tells the client what happened to the version. CLIs that do
// not know the detail say that the version was not found.
func unpublishedError(gone *store.UnpublishedError) error {
	err := connect.NewError(connect.CodeNotFound, gone)
	if detail, detailErr := connect.NewErrorDetail(&skillsctlv1.Unpublished{Version: gone.Version}); detailErr == nil {
		err.AddDetail(detail)
	}
	return err
}

func (s *Service) GetSkillContent(ctx context.Context, req *connect.Request[skillsctlv1.GetSkillContentRequest]) (*connect.Response[skillsctlv1.GetSkillContentResponse], error) {
	content, ver, err := s.store.GetSkillContent(ctx, req.Msg.Name, req.Msg.Version, req.Msg.Digest)
	if err != nil {
		if gone := (*store.UnpublishedError)(nil); errors.As(err, &gone) {
			return nil, unpublishedError(gone)
		}
		if errors.Is(err, store.ErrNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, err)
		}
		if errors.Is(err, store.ErrDigestMismatch) {
			// The CLI reports this code as tampering, so use it for nothing else.
			return nil, connect.NewError(connect.CodeFailedPrecondition, err)
		}
		return nil, internalError(fmt.Sprintf("get content of %q", req.Msg.Name), err)
	}

	if !req.Msg.Preview {
		s.countInstall(ctx, req.Msg.Name)
	}

	return connect.NewResponse(&skillsctlv1.GetSkillContentResponse{
		Content: content,
		Version: ver,
	}), nil
}

// countInstall must not fail an install, or hold it up for long.
func (s *Service) countInstall(ctx context.Context, name string) {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if err := s.store.CountInstall(ctx, name); err != nil {
		log.Printf("an install of %q was not counted: %.500q", name, err.Error())
	}
}
