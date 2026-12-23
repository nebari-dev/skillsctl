package registry_test

import (
	"bytes"
	"context"
	"errors"
	"log"
	"strings"
	"testing"

	"connectrpc.com/connect"

	"github.com/nebari-dev/skillsctl/backend/internal/auth"
	"github.com/nebari-dev/skillsctl/backend/internal/registry"
	"github.com/nebari-dev/skillsctl/backend/internal/store"
	skillsctlv1 "github.com/nebari-dev/skillsctl/gen/go/skillsctl/v1"
)

// failingRepo fails reads with getErr and everything else with err.
type failingRepo struct{ err, getErr error }

func (r failingRepo) ListSkills(context.Context, []string, skillsctlv1.SkillSource, int32, string) ([]*skillsctlv1.Skill, string, error) {
	return nil, "", r.err
}

func (r failingRepo) GetSkill(context.Context, string) (*skillsctlv1.Skill, []*skillsctlv1.SkillVersion, error) {
	return nil, nil, r.getErr
}

func (r failingRepo) CreateSkillVersion(context.Context, *skillsctlv1.Skill, *skillsctlv1.SkillVersion, []byte) error {
	return r.err
}

func (r failingRepo) GetSkillContent(context.Context, string, string, string) ([]byte, *skillsctlv1.SkillVersion, error) {
	return nil, nil, r.err
}

func (r failingRepo) Unpublish(context.Context, store.Unpublish) ([]*skillsctlv1.SkillVersion, error) {
	return nil, r.err
}

func (r failingRepo) CountInstall(context.Context, string) error { return r.err }

func TestInternalErrorsStayOnTheServer(t *testing.T) {
	const detail = "dial tcp 10.0.0.5:5432: password authentication failed for user skills"
	dbErr := errors.New(detail)
	list := func(s *registry.Service) error {
		_, err := s.ListSkills(context.Background(), connect.NewRequest(&skillsctlv1.ListSkillsRequest{}))
		return err
	}
	publish := func(s *registry.Service) error {
		ctx := auth.WithClaims(context.Background(), &auth.Claims{Subject: "u"})
		_, err := s.PublishSkill(ctx, connect.NewRequest(&skillsctlv1.PublishSkillRequest{
			Name: "a-skill", Version: "1.0.0", Description: "d", Content: []byte("---\nname: a-skill\ndescription: d\n---\n"),
		}))
		return err
	}
	tests := []struct {
		name     string
		repo     failingRepo
		call     func(*registry.Service) error
		wantCode connect.Code
		wantMsg  string
	}{
		{name: "list", repo: failingRepo{err: dbErr}, call: list, wantCode: connect.CodeInternal},
		{name: "list with a page token", repo: failingRepo{err: store.ErrPaginationNotSupported}, call: list, wantCode: connect.CodeUnimplemented, wantMsg: "pagination"},
		{name: "get", repo: failingRepo{getErr: dbErr}, wantCode: connect.CodeInternal, call: func(s *registry.Service) error {
			_, err := s.GetSkill(context.Background(), connect.NewRequest(&skillsctlv1.GetSkillRequest{Name: "a-skill"}))
			return err
		}},
		{name: "publish", repo: failingRepo{err: dbErr}, call: publish, wantCode: connect.CodeInternal},
		{name: "read back after publishing", repo: failingRepo{getErr: dbErr}, call: publish, wantCode: connect.CodeInternal},
		{name: "content", repo: failingRepo{err: dbErr}, wantCode: connect.CodeInternal, call: func(s *registry.Service) error {
			_, err := s.GetSkillContent(context.Background(), connect.NewRequest(&skillsctlv1.GetSkillContentRequest{Name: "a-skill"}))
			return err
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var logged bytes.Buffer
			old := log.Writer()
			log.SetOutput(&logged)
			t.Cleanup(func() { log.SetOutput(old) })

			err := tt.call(registry.NewService(tt.repo))
			if connect.CodeOf(err) != tt.wantCode {
				t.Fatalf("error = %v, want code %v", err, tt.wantCode)
			}
			if !strings.Contains(err.Error(), tt.wantMsg) || strings.Contains(err.Error(), detail) {
				t.Errorf("the client gets %q", err)
			}
			if wantLog := tt.wantCode == connect.CodeInternal; strings.Contains(logged.String(), detail) != wantLog {
				t.Errorf("log = %q, want the detail in it: %v", logged.String(), wantLog)
			}
		})
	}
}

func TestInternalErrorLogIsOneShortLine(t *testing.T) {
	name := "a\nforged line" + strings.Repeat("\x00", 1<<20)
	var logged bytes.Buffer
	old := log.Writer()
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(old) })

	svc := registry.NewService(failingRepo{getErr: errors.New("get skill " + name)})
	if _, err := svc.GetSkill(context.Background(), connect.NewRequest(&skillsctlv1.GetSkillRequest{Name: name})); err == nil {
		t.Fatal("want an error")
	}
	if lines := strings.Count(logged.String(), "\n"); lines != 1 || logged.Len() > 4096 {
		t.Errorf("logged %d lines and %d bytes, want one short line", lines, logged.Len())
	}
}
