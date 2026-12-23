package registry_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"connectrpc.com/connect"
	skillsctlv1 "github.com/nebari-dev/skillsctl/gen/go/skillsctl/v1"

	"github.com/nebari-dev/skillsctl/backend/internal/auth"
	"github.com/nebari-dev/skillsctl/backend/internal/registry"
	"github.com/nebari-dev/skillsctl/backend/internal/store"
)

var ann = &auth.Claims{Subject: "ann-id", Email: "ann@example.com"}

func as(claims *auth.Claims) context.Context {
	if claims == nil {
		return context.Background()
	}
	return auth.WithClaims(context.Background(), claims)
}

// newDemo returns a service where ann has published demo 1.0.0 and 1.1.0, and
// has unpublished 0.9.0.
func newDemo(t *testing.T) *registry.Service {
	t.Helper()
	svc := registry.NewService(store.NewMemory(nil))
	for _, v := range []string{"0.9.0", "1.0.0", "1.1.0"} {
		if _, err := svc.PublishSkill(as(ann), connect.NewRequest(&skillsctlv1.PublishSkillRequest{
			Name: "demo", Version: v, Description: "d", Content: skillMd("demo", v),
		})); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.UnpublishSkill(as(ann), connect.NewRequest(&skillsctlv1.UnpublishSkillRequest{
		Name: "demo", Version: "0.9.0", Reason: "first reason",
	})); err != nil {
		t.Fatal(err)
	}
	return svc
}

// checkError checks the code, and whether the error says that the version was
// unpublished.
func checkError(t *testing.T, err error, wantCode connect.Code, wantReason string) {
	t.Helper()
	var connectErr *connect.Error
	if !errors.As(err, &connectErr) || connectErr.Code() != wantCode {
		t.Fatalf("error = %v, want code %v", err, wantCode)
	}
	reason := ""
	for _, d := range connectErr.Details() {
		msg, err := d.Value()
		if err != nil {
			t.Fatal(err)
		}
		if u, ok := msg.(*skillsctlv1.Unpublished); ok {
			reason = u.Version.GetUnpublishReason()
		}
	}
	if reason != wantReason {
		t.Errorf("reason in the error detail = %q, want %q", reason, wantReason)
	}
}

func versionList(versions []*skillsctlv1.SkillVersion) string {
	var s []string
	for _, v := range versions {
		s = append(s, v.Version)
	}
	return strings.Join(s, " ")
}

func TestUnpublishSkill(t *testing.T) {
	tests := []struct {
		name                  string
		claims                *auth.Claims
		skill, version        string
		all                   bool
		reason                string
		wantBy                string
		wantCode              connect.Code
		wantUnpublishedReason string
		wantVersions          string // default: version
	}{
		{name: "owner", claims: ann, skill: "demo", version: "1.1.0", reason: "contained a key", wantBy: "ann@example.com"},
		{name: "no reason", claims: ann, skill: "demo", version: "1.1.0", wantBy: "ann@example.com"},
		{name: "token without an email", claims: &auth.Claims{Subject: "ann-id"}, skill: "demo", version: "1.1.0", wantBy: "ann-id"},
		{name: "longest reason", claims: ann, skill: "demo", version: "1.1.0", reason: strings.Repeat("é", 500), wantBy: "ann@example.com"},
		{name: "reason too long", claims: ann, skill: "demo", version: "1.1.0", reason: strings.Repeat("a", 501), wantCode: connect.CodeInvalidArgument},
		{name: "escape sequence in the reason", claims: ann, skill: "demo", version: "1.1.0", reason: "\x1b[2J", wantCode: connect.CodeInvalidArgument},
		{name: "NUL in the reason", claims: ann, skill: "demo", version: "1.1.0", reason: "a\x00b", wantCode: connect.CodeInvalidArgument},
		{name: "every version", claims: ann, skill: "demo", all: true, reason: "gone", wantBy: "ann@example.com", wantVersions: "1.0.0 1.1.0"},
		{name: "neither a version nor all", claims: ann, skill: "demo", wantCode: connect.CodeInvalidArgument},
		{name: "both a version and all", claims: ann, skill: "demo", version: "1.1.0", all: true, wantCode: connect.CodeInvalidArgument},
		{name: "invalid version", claims: ann, skill: "demo", version: "1", wantCode: connect.CodeInvalidArgument},
		{name: "invalid name", claims: ann, skill: "../demo", version: "1.1.0", wantCode: connect.CodeInvalidArgument},
		{name: "another user", claims: &auth.Claims{Subject: "bob-id", Email: "ann@example.com"}, skill: "demo", version: "1.1.0", wantCode: connect.CodePermissionDenied},
		{name: "not logged in", skill: "demo", version: "1.1.0", wantCode: connect.CodeUnauthenticated},
		{name: "missing version", claims: ann, skill: "demo", version: "9.0.0", wantCode: connect.CodeNotFound},
		{name: "missing skill", claims: ann, skill: "nope", version: "1.0.0", wantCode: connect.CodeNotFound},
		{name: "already unpublished", claims: ann, skill: "demo", version: "0.9.0", reason: "other", wantCode: connect.CodeNotFound, wantUnpublishedReason: "first reason"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := newDemo(t)
			resp, err := svc.UnpublishSkill(as(tt.claims), connect.NewRequest(&skillsctlv1.UnpublishSkillRequest{
				Name: tt.skill, Version: tt.version, AllVersions: tt.all, Reason: tt.reason,
			}))
			wantLatest := "1.1.0"
			if tt.wantCode != 0 {
				checkError(t, err, tt.wantCode, tt.wantUnpublishedReason)
			} else {
				if err != nil {
					t.Fatal(err)
				}
				wantLatest = "1.0.0"
				wantVersions := tt.version
				if tt.wantVersions != "" {
					wantVersions, wantLatest = tt.wantVersions, ""
				}
				if got := versionList(resp.Msg.Unpublished); got != wantVersions {
					t.Fatalf("unpublished %q, want %q", got, wantVersions)
				}
				if v := resp.Msg.Unpublished[0]; v.UnpublishedBy != tt.wantBy || v.UnpublishedBySubject != "ann-id" || v.UnpublishReason != tt.reason || v.UnpublishedAt == nil {
					t.Errorf("record = %v", v)
				}
			}
			skill, err := svc.GetSkill(as(ann), connect.NewRequest(&skillsctlv1.GetSkillRequest{Name: "demo"}))
			if err != nil {
				t.Fatal(err)
			}
			if got := skill.Msg.Skill.LatestVersion; got != wantLatest {
				t.Errorf("latest = %q, want %q", got, wantLatest)
			}
		})
	}
}

func TestReadUnpublished(t *testing.T) {
	svc := newDemo(t)
	contents := []struct{ name, version, digest string }{
		{name: "version", version: "0.9.0"},
		// Not a digest mismatch, which the CLI reports as tampering.
		{name: "version with another digest", version: "0.9.0", digest: "sha256:nope"},
	}
	for _, tt := range contents {
		t.Run(tt.name, func(t *testing.T) {
			_, err := svc.GetSkillContent(as(ann), connect.NewRequest(&skillsctlv1.GetSkillContentRequest{
				Name: "demo", Version: tt.version, Digest: tt.digest,
			}))
			checkError(t, err, connect.CodeNotFound, "first reason")
		})
	}

	t.Run("listed separately", func(t *testing.T) {
		resp, err := svc.GetSkill(as(ann), connect.NewRequest(&skillsctlv1.GetSkillRequest{Name: "demo"}))
		if err != nil {
			t.Fatal(err)
		}
		if got := versionList(resp.Msg.Versions); got != "1.0.0 1.1.0" {
			t.Errorf("versions = %q", got)
		}
		if got := versionList(resp.Msg.UnpublishedVersions); got != "0.9.0" {
			t.Errorf("unpublished versions = %q", got)
		}
	})
}
