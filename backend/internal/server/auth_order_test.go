package server_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"

	"github.com/nebari-dev/skillsctl/backend/internal/auth"
	"github.com/nebari-dev/skillsctl/backend/internal/server"
	"github.com/nebari-dev/skillsctl/backend/internal/store"
	skillsctlv1 "github.com/nebari-dev/skillsctl/gen/go/skillsctl/v1"
	"github.com/nebari-dev/skillsctl/gen/go/skillsctl/v1/skillsctlv1connect"
)

type countingValidator struct{ calls int }

func (v *countingValidator) Validate(_ context.Context, token string) (*auth.Claims, error) {
	v.calls++
	if token != "good" {
		return nil, errors.New("bad token")
	}
	return &auth.Claims{Subject: "ann", Email: "ann@example.com"}, nil
}

// readTracker records whether anything read the request body.
type readTracker struct {
	io.Reader
	read bool
}

func (r *readTracker) Read(p []byte) (int, error) {
	r.read = true
	return r.Reader.Read(p)
}

func TestTokenIsCheckedBeforeBodyIsRead(t *testing.T) {
	const publish = "/skillsctl.v1.RegistryService/PublishSkill"
	tests := []struct {
		name, contentType, authorization string
		wantRead                         bool
	}{
		{name: "connect, no token", contentType: "application/proto"},
		{name: "connect, bad token", contentType: "application/proto", authorization: "Bearer bad"},
		{name: "json, no token", contentType: "application/json"},
		{name: "grpc, no token", contentType: "application/grpc"},
		{name: "grpc-web, no token", contentType: "application/grpc-web"},
		{name: "unknown content type, no token", contentType: "text/plain"},
		{name: "good token", contentType: "application/proto", authorization: "Bearer good", wantRead: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := server.New(store.NewMemory(nil), &countingValidator{}, auth.Config{})
			body := &readTracker{Reader: strings.NewReader("body")}
			req := httptest.NewRequest(http.MethodPost, publish, body)
			req.Header.Set("Content-Type", tt.contentType)
			if tt.authorization != "" {
				req.Header.Set("Authorization", tt.authorization)
			}
			srv.Handler().ServeHTTP(httptest.NewRecorder(), req)
			if body.read != tt.wantRead {
				t.Errorf("body read = %v, want %v", body.read, tt.wantRead)
			}
		})
	}
}

func TestUnauthenticatedErrorReachesClient(t *testing.T) {
	big := bytes.Repeat([]byte("x"), 4<<20) // the server replies without reading this
	tests := []struct {
		name string
		opts []connect.ClientOption
	}{
		{name: "connect"},
		{name: "json", opts: []connect.ClientOption{connect.WithProtoJSON()}},
		{name: "grpc-web", opts: []connect.ClientOption{connect.WithGRPCWeb()}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			validator := &countingValidator{}
			ts := httptest.NewServer(server.New(store.NewMemory(nil), validator, auth.Config{}).Handler())
			defer ts.Close()
			client := skillsctlv1connect.NewRegistryServiceClient(http.DefaultClient, ts.URL, tt.opts...)

			_, err := client.PublishSkill(context.Background(), connect.NewRequest(&skillsctlv1.PublishSkillRequest{Content: big}))
			if connect.CodeOf(err) != connect.CodeUnauthenticated || !strings.Contains(err.Error(), "missing bearer token") {
				t.Errorf("got %v, want unauthenticated: missing bearer token", err)
			}

			req := connect.NewRequest(&skillsctlv1.PublishSkillRequest{
				Name: "demo", Version: "1.0.0", Description: "d", Content: []byte("---\nname: demo\ndescription: d\n---\n"),
			})
			req.Header().Set("Authorization", "Bearer good")
			resp, err := client.PublishSkill(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			if resp.Msg.Skill.Owner != "ann" {
				t.Errorf("owner = %q, want ann", resp.Msg.Skill.Owner)
			}
			if validator.calls != 1 {
				t.Errorf("token validated %d times, want once", validator.calls)
			}
		})
	}
}
