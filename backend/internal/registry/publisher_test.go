package registry_test

import (
	"testing"

	"connectrpc.com/connect"

	"github.com/nebari-dev/skillsctl/backend/internal/auth"
	skillsctlv1 "github.com/nebari-dev/skillsctl/gen/go/skillsctl/v1"
)

func TestPublishRecordsPublisher(t *testing.T) {
	tests := []struct {
		name   string
		claims *auth.Claims
		wantBy string
	}{
		{name: "email", claims: ann, wantBy: "ann@example.com"},
		{name: "no verified email", claims: &auth.Claims{Subject: "ann-id"}, wantBy: "ann-id"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := newDemo(t)
			resp, err := svc.PublishSkill(as(tt.claims), connect.NewRequest(&skillsctlv1.PublishSkillRequest{
				Name: "demo", Version: "2.0.0", Description: "Demo", Content: []byte("---\nname: demo\ndescription: Demo\n---\n"),
			}))
			if err != nil {
				t.Fatal(err)
			}
			if v := resp.Msg.Version; v.PublishedBy != tt.wantBy || v.PublishedBySubject != "ann-id" {
				t.Errorf("published by %q (%q), want %q (ann-id)", v.PublishedBy, v.PublishedBySubject, tt.wantBy)
			}
		})
	}
}
