package registry_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	skillsctlv1 "github.com/nebari-dev/skillsctl/gen/go/skillsctl/v1"
	"github.com/nebari-dev/skillsctl/gen/go/skillsctl/v1/skillsctlv1connect"

	"github.com/nebari-dev/skillsctl/backend/internal/auth"
	"github.com/nebari-dev/skillsctl/backend/internal/registry"
	"github.com/nebari-dev/skillsctl/backend/internal/store"
	"github.com/nebari-dev/skillsctl/internal/skillpkg"
)

func testSkills() []*skillsctlv1.Skill {
	return []*skillsctlv1.Skill{
		{
			Name:          "data-pipeline",
			Description:   "Data pipeline utilities",
			Owner:         "data-eng",
			Tags:          []string{"data", "spark", "go"},
			LatestVersion: "1.3.0",
			InstallCount:  47,
			Source:        skillsctlv1.SkillSource_SKILL_SOURCE_INTERNAL,
		},
		{
			Name:          "code-review",
			Description:   "Code review helpers",
			Owner:         "platform",
			Tags:          []string{"review", "quality"},
			LatestVersion: "0.9.1",
			InstallCount:  23,
			Source:        skillsctlv1.SkillSource_SKILL_SOURCE_INTERNAL,
		},
	}
}

func newTestClient(t *testing.T) skillsctlv1connect.RegistryServiceClient {
	t.Helper()
	svc := registry.NewService(store.NewMemory(testSkills()))
	mux := http.NewServeMux()
	path, handler := skillsctlv1connect.NewRegistryServiceHandler(svc)
	mux.Handle(path, handler)
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return skillsctlv1connect.NewRegistryServiceClient(http.DefaultClient, ts.URL)
}

func TestRegistryService_ListSkills(t *testing.T) {
	tests := []struct {
		name      string
		req       *skillsctlv1.ListSkillsRequest
		wantCount int
	}{
		{
			name:      "list all",
			req:       &skillsctlv1.ListSkillsRequest{},
			wantCount: 2,
		},
		{
			name:      "filter by tag",
			req:       &skillsctlv1.ListSkillsRequest{Tags: []string{"go"}},
			wantCount: 1,
		},
		{
			name:      "filter by nonexistent tag",
			req:       &skillsctlv1.ListSkillsRequest{Tags: []string{"nope"}},
			wantCount: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := newTestClient(t)
			resp, err := client.ListSkills(context.Background(), connect.NewRequest(tt.req))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(resp.Msg.Skills) != tt.wantCount {
				t.Errorf("expected %d skills, got %d", tt.wantCount, len(resp.Msg.Skills))
			}
		})
	}
}

func TestRegistryService_GetSkill(t *testing.T) {
	tests := []struct {
		name    string
		req     *skillsctlv1.GetSkillRequest
		wantErr bool
	}{
		{
			name: "existing skill",
			req:  &skillsctlv1.GetSkillRequest{Name: "data-pipeline"},
		},
		{
			name:    "nonexistent skill",
			req:     &skillsctlv1.GetSkillRequest{Name: "nope"},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := newTestClient(t)
			resp, err := client.GetSkill(context.Background(), connect.NewRequest(tt.req))
			if tt.wantErr {
				if err == nil {
					t.Error("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if resp.Msg.Skill.Name != tt.req.Name {
				t.Errorf("expected %q, got %q", tt.req.Name, resp.Msg.Skill.Name)
			}
		})
	}
}

func TestRegistryService_PublishSkill(t *testing.T) {
	tests := []struct {
		name     string
		req      *skillsctlv1.PublishSkillRequest
		wantCode connect.Code
		wantMsg  string
	}{
		{
			name: "valid publish",
			req: &skillsctlv1.PublishSkillRequest{
				Name:        "my-skill",
				Version:     "1.0.0",
				Description: "A useful skill",
				Tags:        []string{"go", "testing"},
				Content:     skillMd("my-skill", "# My Skill"),
			},
		},
		{
			name: "content without frontmatter",
			req: &skillsctlv1.PublishSkillRequest{
				Name:        "my-skill",
				Version:     "1.0.0",
				Description: "A useful skill",
				Content:     []byte("# My Skill"),
			},
			wantCode: connect.CodeInvalidArgument,
			wantMsg:  "must start with YAML frontmatter",
		},
		{
			name: "invalid name",
			req: &skillsctlv1.PublishSkillRequest{
				Name:        "A",
				Version:     "1.0.0",
				Description: "desc",
				Content:     skillMd("A", "content"),
			},
			wantCode: connect.CodeInvalidArgument,
			wantMsg:  "name must be",
		},
		{
			name: "invalid version",
			req: &skillsctlv1.PublishSkillRequest{
				Name:        "my-skill",
				Version:     "not-semver",
				Description: "desc",
				Content:     skillMd("my-skill", "content"),
			},
			wantCode: connect.CodeInvalidArgument,
			wantMsg:  "not valid semver",
		},
		{
			name: "empty content",
			req: &skillsctlv1.PublishSkillRequest{
				Name:        "my-skill",
				Version:     "1.0.0",
				Description: "desc",
				Content:     nil,
			},
			wantCode: connect.CodeInvalidArgument,
			wantMsg:  "content is required",
		},
		{
			name: "NUL in description",
			req: &skillsctlv1.PublishSkillRequest{
				Name:        "nul-skill",
				Version:     "1.0.0",
				Description: "a\x00b",
				Changelog:   "",
				Content:     skillMd("nul-skill", "x"),
			},
			wantCode: connect.CodeInvalidArgument,
			wantMsg:  "NUL",
		},
		{
			name: "NUL in changelog",
			req: &skillsctlv1.PublishSkillRequest{
				Name:        "nul-skill",
				Version:     "1.0.0",
				Description: "d",
				Changelog:   "a\x00b",
				Content:     skillMd("nul-skill", "x"),
			},
			wantCode: connect.CodeInvalidArgument,
			wantMsg:  "NUL",
		},
		{
			name: "escape sequence in description",
			req: &skillsctlv1.PublishSkillRequest{
				Name:        "escape-skill",
				Version:     "1.0.0",
				Description: "a\x1b[2K",
				Changelog:   "",
				Content:     skillMd("escape-skill", "x"),
			},
			wantCode: connect.CodeInvalidArgument,
			wantMsg:  "description contains the control character U+001B",
		},
		{
			name: "C1 control in changelog",
			req: &skillsctlv1.PublishSkillRequest{
				Name:        "escape-skill",
				Version:     "1.0.0",
				Description: "d\n\tmore",
				Changelog:   "a\u009b2K",
				Content:     skillMd("escape-skill", "x"),
			},
			wantCode: connect.CodeInvalidArgument,
			wantMsg:  "changelog contains the control character U+009B",
		},
		{
			name: "empty description",
			req: &skillsctlv1.PublishSkillRequest{
				Name:        "my-skill",
				Version:     "1.0.0",
				Description: "",
				Content:     skillMd("my-skill", "content"),
			},
			wantCode: connect.CodeInvalidArgument,
			wantMsg:  "description is required",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := registry.NewService(store.NewMemory(nil))
			ctx := auth.WithClaims(context.Background(), &auth.Claims{
				Subject: "user-123",
				Email:   "user@example.com",
			})
			resp, err := svc.PublishSkill(ctx, connect.NewRequest(tt.req))
			if tt.wantCode != 0 {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				if connectErr := new(connect.Error); errors.As(err, &connectErr) {
					if connectErr.Code() != tt.wantCode {
						t.Errorf("expected code %v, got %v: %s", tt.wantCode, connectErr.Code(), connectErr.Message())
					}
					if !strings.Contains(connectErr.Message(), tt.wantMsg) {
						t.Errorf("expected message containing %q, got %q", tt.wantMsg, connectErr.Message())
					}
				} else {
					t.Errorf("expected connect.Error, got %T: %v", err, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if resp.Msg.Skill.Name != tt.req.Name {
				t.Errorf("expected skill name %q, got %q", tt.req.Name, resp.Msg.Skill.Name)
			}
			if resp.Msg.Version.Version != tt.req.Version {
				t.Errorf("expected version %q, got %q", tt.req.Version, resp.Msg.Version.Version)
			}
			if resp.Msg.Version.Digest == "" {
				t.Error("expected non-empty digest")
			}
		})
	}
}

func TestRegistryService_PublishSkill_Unauthenticated(t *testing.T) {
	svc := registry.NewService(store.NewMemory(nil))
	_, err := svc.PublishSkill(context.Background(), connect.NewRequest(&skillsctlv1.PublishSkillRequest{
		Name:        "my-skill",
		Version:     "1.0.0",
		Description: "desc",
		Content:     []byte("content"),
	}))
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	var connectErr *connect.Error
	if errors.As(err, &connectErr) {
		if connectErr.Code() != connect.CodeUnauthenticated {
			t.Errorf("expected CodeUnauthenticated, got %v", connectErr.Code())
		}
	} else {
		t.Errorf("expected connect.Error, got %T: %v", err, err)
	}
}

func TestRegistryService_GetSkillContent(t *testing.T) {
	svc := registry.NewService(store.NewMemory(nil))
	ctx := auth.WithClaims(context.Background(), &auth.Claims{
		Subject: "user-123",
		Email:   "user@example.com",
	})
	_, err := svc.PublishSkill(ctx, connect.NewRequest(&skillsctlv1.PublishSkillRequest{
		Name:        "my-skill",
		Version:     "1.0.0",
		Description: "A useful skill",
		Content:     skillMd("my-skill", "# My Skill\nContent here"),
	}))
	if err != nil {
		t.Fatalf("setup publish: %v", err)
	}

	tests := []struct {
		name     string
		req      *skillsctlv1.GetSkillContentRequest
		wantCode connect.Code
	}{
		{
			name: "get by name and version",
			req:  &skillsctlv1.GetSkillContentRequest{Name: "my-skill", Version: "1.0.0"},
		},
		{
			name: "get latest",
			req:  &skillsctlv1.GetSkillContentRequest{Name: "my-skill"},
		},
		{
			name:     "nonexistent skill",
			req:      &skillsctlv1.GetSkillContentRequest{Name: "nope", Version: "1.0.0"},
			wantCode: connect.CodeNotFound,
		},
		{
			name:     "digest mismatch",
			req:      &skillsctlv1.GetSkillContentRequest{Name: "my-skill", Version: "1.0.0", Digest: "sha256:wrong"},
			wantCode: connect.CodeFailedPrecondition,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, err := svc.GetSkillContent(ctx, connect.NewRequest(tt.req))
			if tt.wantCode != 0 {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				if connectErr := new(connect.Error); errors.As(err, &connectErr) {
					if connectErr.Code() != tt.wantCode {
						t.Errorf("expected code %v, got %v", tt.wantCode, connectErr.Code())
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(resp.Msg.Content) == 0 {
				t.Error("expected non-empty content")
			}
			if resp.Msg.Version == nil {
				t.Error("expected version metadata")
			}
		})
	}
}

func TestRegistryService_GetSkillContent_Unauthenticated(t *testing.T) {
	svc := registry.NewService(store.NewMemory(nil))
	ctx := auth.WithClaims(context.Background(), &auth.Claims{
		Subject: "user-123",
		Email:   "user@example.com",
	})
	_, err := svc.PublishSkill(ctx, connect.NewRequest(&skillsctlv1.PublishSkillRequest{
		Name:        "my-skill",
		Version:     "1.0.0",
		Description: "A useful skill",
		Content:     skillMd("my-skill", "# My Skill"),
	}))
	if err != nil {
		t.Fatalf("setup publish: %v", err)
	}

	// GetSkillContent without claims should succeed (read operation)
	resp, err := svc.GetSkillContent(context.Background(), connect.NewRequest(&skillsctlv1.GetSkillContentRequest{
		Name:    "my-skill",
		Version: "1.0.0",
	}))
	if err != nil {
		t.Fatalf("expected unauthenticated GetSkillContent to succeed, got: %v", err)
	}
	if len(resp.Msg.Content) == 0 {
		t.Error("expected non-empty content")
	}
}

func TestPublishSkill_TarballValidated(t *testing.T) {
	bad := buildTarGzNoSkillMd(t)
	svc := registry.NewService(store.NewMemory(nil), registry.WithLimits(skillpkg.DefaultLimits()))
	ctx := auth.WithClaims(context.Background(), &auth.Claims{Subject: "user-123", Email: "user@example.com"})
	_, err := svc.PublishSkill(ctx, connect.NewRequest(&skillsctlv1.PublishSkillRequest{
		Name: "demo", Version: "0.1.0", Description: "d", Content: bad,
	}))
	if err == nil {
		t.Fatal("want error")
	}
	var connErr *connect.Error
	if !errors.As(err, &connErr) || connErr.Code() != connect.CodeInvalidArgument {
		t.Fatalf("want InvalidArgument, got %v", err)
	}
	if !strings.Contains(connErr.Message(), "missing at tarball root") {
		t.Errorf("want the tarball validation error, got %q", connErr.Message())
	}
}

func TestPublishSkill_LegacySingleFileStillAccepted(t *testing.T) {
	svc := registry.NewService(store.NewMemory(nil), registry.WithLimits(skillpkg.DefaultLimits()))
	ctx := auth.WithClaims(context.Background(), &auth.Claims{Subject: "user-123", Email: "user@example.com"})
	_, err := svc.PublishSkill(ctx, connect.NewRequest(&skillsctlv1.PublishSkillRequest{
		Name: "demo", Version: "0.1.0", Description: "d", Content: skillMd("demo", "# SKILL.md\n"),
	}))
	if err != nil {
		t.Fatalf("legacy single-file publish failed: %v", err)
	}
}

// skillMd returns SKILL.md content with the frontmatter publishing requires.
func skillMd(name, body string) []byte {
	return []byte("---\nname: " + name + "\ndescription: Test skill.\n---\n" + body)
}

func buildTarGzNoSkillMd(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	hdr := &tar.Header{Name: "other.md", Mode: 0o644, Size: 1, Typeflag: tar.TypeReg}
	_ = tw.WriteHeader(hdr)
	_, _ = tw.Write([]byte("x"))
	_ = tw.Close()
	_ = gw.Close()
	return buf.Bytes()
}
