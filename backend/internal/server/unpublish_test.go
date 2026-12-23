package server_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"

	"github.com/nebari-dev/skillsctl/backend/internal/auth"
	"github.com/nebari-dev/skillsctl/backend/internal/server"
	"github.com/nebari-dev/skillsctl/backend/internal/store"
	skillsctlv1 "github.com/nebari-dev/skillsctl/gen/go/skillsctl/v1"
	"github.com/nebari-dev/skillsctl/gen/go/skillsctl/v1/skillsctlv1connect"
)

func TestUnpublishAuthorization(t *testing.T) {
	const denied = connect.CodePermissionDenied
	tests := []struct {
		name       string
		adminGroup string
		claims     auth.Claims
		skill      string
		wantCode   connect.Code
	}{
		{name: "owner", adminGroup: "admins", claims: auth.Claims{Subject: "ann"}, skill: "demo"},
		{name: "admin", adminGroup: "admins", claims: auth.Claims{Subject: "boss", Groups: []string{"devs", "admins"}}, skill: "demo"},
		{name: "admin on a built-in skill", adminGroup: "admins", claims: auth.Claims{Subject: "boss", Groups: []string{"admins"}}, skill: "built-in"},
		{name: "another user", adminGroup: "admins", claims: auth.Claims{Subject: "bob", Groups: []string{"devs"}}, skill: "demo", wantCode: denied},
		{name: "a group with a similar name", adminGroup: "admins", claims: auth.Claims{Subject: "bob", Groups: []string{"/admins", "Admins"}}, skill: "demo", wantCode: denied},
		{name: "no admin group", claims: auth.Claims{Subject: "boss", Groups: []string{"admins", "skillsctl-admins", ""}}, skill: "demo", wantCode: denied},
		{name: "owner without an admin group", claims: auth.Claims{Subject: "ann"}, skill: "demo"},
	}
	for _, tt := range tests {
		for _, version := range []string{"1.0.0", ""} {
			t.Run(tt.name+" version "+version, func(t *testing.T) {
				ctx := context.Background()
				repo := store.NewMemory(nil)
				for name, owner := range map[string]string{"demo": "ann", "built-in": "system:seed"} {
					if err := repo.CreateSkillVersion(ctx, &skillsctlv1.Skill{Name: name, Owner: owner},
						&skillsctlv1.SkillVersion{Version: "1.0.0"}, []byte("content")); err != nil {
						t.Fatal(err)
					}
				}
				srv := server.New(repo, &stubValidator{claims: &tt.claims}, auth.Config{AdminGroup: tt.adminGroup})
				ts := httptest.NewServer(srv.Handler())
				defer ts.Close()

				req := connect.NewRequest(&skillsctlv1.UnpublishSkillRequest{Name: tt.skill, Version: version, AllVersions: version == ""})
				req.Header().Set("Authorization", "Bearer token")
				_, err := skillsctlv1connect.NewRegistryServiceClient(http.DefaultClient, ts.URL).UnpublishSkill(ctx, req)
				if tt.wantCode == 0 && err != nil {
					t.Fatal(err)
				}
				if tt.wantCode != 0 && connect.CodeOf(err) != tt.wantCode {
					t.Fatalf("error = %v, want %v", err, tt.wantCode)
				}
				_, _, contentErr := repo.GetSkillContent(ctx, tt.skill, "1.0.0", "")
				if (contentErr == nil) != (tt.wantCode != 0) {
					t.Errorf("content error = %v", contentErr)
				}

				// Being an admin gives no right to publish to the skill.
				if tt.claims.Subject == "ann" {
					return
				}
				publish := connect.NewRequest(&skillsctlv1.PublishSkillRequest{
					Name: tt.skill, Version: "2.0.0", Description: "d", Content: []byte("---\nname: " + tt.skill + "\ndescription: d\n---\n"),
				})
				publish.Header().Set("Authorization", "Bearer token")
				_, err = skillsctlv1connect.NewRegistryServiceClient(http.DefaultClient, ts.URL).PublishSkill(ctx, publish)
				if connect.CodeOf(err) != denied {
					t.Errorf("publish: error = %v, want %v", err, denied)
				}
			})
		}
	}
}
