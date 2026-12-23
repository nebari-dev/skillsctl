package server_test

import (
	"context"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"

	"github.com/nebari-dev/skillsctl/backend/internal/auth"
	"github.com/nebari-dev/skillsctl/backend/internal/server"
	"github.com/nebari-dev/skillsctl/backend/internal/store"
	skillsctlv1 "github.com/nebari-dev/skillsctl/gen/go/skillsctl/v1"
	"github.com/nebari-dev/skillsctl/gen/go/skillsctl/v1/skillsctlv1connect"
	"github.com/nebari-dev/skillsctl/internal/skillpkg"
)

func TestPublishSizeLimits(t *testing.T) {
	const kb = 1 << 10
	limits := skillpkg.Limits{MaxPackedBytes: 600 * kb, MaxTotalBytes: 2000 * kb, MaxFiles: 5, MaxFileBytes: 500 * kb}
	const header = "---\nname: demo\ndescription: d\n---\n"
	// content is a valid SKILL.md of exactly size bytes.
	content := func(size int) []byte { return []byte(header + strings.Repeat("x", size-len(header))) }
	// tarball is large even when packed, because its second file is random.
	tarball := func(size int) []byte {
		random := make([]byte, size)
		for i := range random {
			random[i] = byte(rand.Uint32()) //nolint:gosec // any incompressible data will do
		}
		return packSkill(t, map[string][]byte{"SKILL.md": []byte(header), "data.bin": random})
	}

	tests := []struct {
		name    string
		limits  skillpkg.Limits
		content []byte
		opts    []connect.ClientOption
		want    connect.Code // zero for success
	}{
		{name: "largest single file", limits: limits, content: content(500 * kb)},
		{name: "largest single file as JSON", limits: limits, content: content(500 * kb), opts: []connect.ClientOption{connect.WithProtoJSON()}},
		{name: "large tarball as JSON", limits: limits, content: tarball(490 * kb), opts: []connect.ClientOption{connect.WithProtoJSON()}},
		{name: "single file over the limit", limits: limits, content: content(500*kb + 1), want: connect.CodeInvalidArgument},
		{name: "request over the limit", limits: limits, content: content(4000 * kb), want: connect.CodeResourceExhausted},
		{name: "small compressed request over the limit", limits: limits, content: content(4000 * kb),
			opts: []connect.ClientOption{connect.WithSendGzip()}, want: connect.CodeResourceExhausted},
		{name: "zero means unlimited", content: content(4000 * kb)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := server.New(store.NewMemory(nil), nil, auth.Config{}, server.WithLimits(tt.limits))
			ts := httptest.NewServer(srv.Handler())
			defer ts.Close()
			client := skillsctlv1connect.NewRegistryServiceClient(http.DefaultClient, ts.URL, tt.opts...)
			_, err := client.PublishSkill(context.Background(), connect.NewRequest(&skillsctlv1.PublishSkillRequest{
				Name: "demo", Version: "1.0.0", Description: "d", Content: tt.content,
			}))
			if tt.want == 0 {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if got := connect.CodeOf(err); err == nil || got != tt.want {
				t.Errorf("got %v, want %v", err, tt.want)
			}
		})
	}
}

func packSkill(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	dir := t.TempDir()
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	content, err := skillpkg.Pack(dir)
	if err != nil {
		t.Fatal(err)
	}
	return content
}
