package registry_test

import (
	"bytes"
	"context"
	"errors"
	"log"
	"os"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	skillsctlv1 "github.com/nebari-dev/skillsctl/gen/go/skillsctl/v1"

	"github.com/nebari-dev/skillsctl/backend/internal/registry"
	"github.com/nebari-dev/skillsctl/backend/internal/store"
)

// countRepo replaces how installs are counted.
type countRepo struct {
	store.Repository
	count func(ctx context.Context) error
}

func (r countRepo) CountInstall(ctx context.Context, name string) error {
	if r.count != nil {
		return r.count(ctx)
	}
	return r.Repository.CountInstall(ctx, name)
}

func TestCountInstall(t *testing.T) {
	hangs := func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }
	fails := func(context.Context) error { return errors.New("disk full") }
	tests := []struct {
		name    string
		req     *skillsctlv1.GetSkillContentRequest
		count   func(ctx context.Context) error
		wantErr bool
		want    int64
		wantLog string
	}{
		{name: "latest version", req: &skillsctlv1.GetSkillContentRequest{Name: "demo"}, want: 1},
		{name: "named version", req: &skillsctlv1.GetSkillContentRequest{Name: "demo", Version: "1.0.0"}, want: 1},
		{name: "preview", req: &skillsctlv1.GetSkillContentRequest{Name: "demo", Preview: true}},
		{name: "missing version", req: &skillsctlv1.GetSkillContentRequest{Name: "demo", Version: "9.0.0"}, wantErr: true},
		{name: "wrong digest", req: &skillsctlv1.GetSkillContentRequest{Name: "demo", Digest: "sha256:0"}, wantErr: true},
		{name: "counting fails", req: &skillsctlv1.GetSkillContentRequest{Name: "demo"}, count: fails, wantLog: "disk full"},
		{name: "counting hangs", req: &skillsctlv1.GetSkillContentRequest{Name: "demo"}, count: hangs, wantLog: "deadline exceeded"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var logged bytes.Buffer
			log.SetOutput(&logged)
			defer log.SetOutput(os.Stderr)
			ctx := context.Background()
			repo := store.NewMemory(nil)
			if err := repo.CreateSkillVersion(ctx, &skillsctlv1.Skill{Name: "demo", Owner: "ann"},
				&skillsctlv1.SkillVersion{Version: "1.0.0", Digest: "sha256:1"}, []byte("content")); err != nil {
				t.Fatal(err)
			}
			svc := registry.NewService(countRepo{Repository: repo, count: tt.count})

			start := time.Now()
			resp, err := svc.GetSkillContent(ctx, connect.NewRequest(tt.req))
			if took := time.Since(start); took > 3*time.Second {
				t.Errorf("took %v", took)
			}
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, want error = %v", err, tt.wantErr)
			}
			if err == nil && string(resp.Msg.Content) != "content" {
				t.Errorf("content = %q", resp.Msg.Content)
			}
			skill, _, err := repo.GetSkill(ctx, "demo")
			if err != nil {
				t.Fatal(err)
			}
			if skill.InstallCount != tt.want {
				t.Errorf("installs = %d, want %d", skill.InstallCount, tt.want)
			}
			if !strings.Contains(logged.String(), tt.wantLog) || (tt.wantLog == "") != (logged.Len() == 0) {
				t.Errorf("log = %q, want %q", logged.String(), tt.wantLog)
			}
		})
	}
}
