package api_test

import (
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nebari-dev/skillsctl/cli/internal/api"
	skillsctlv1 "github.com/nebari-dev/skillsctl/gen/go/skillsctl/v1"
)

// A registry must not be able to make the CLI read without end.
func TestResponseSizeIsLimited(t *testing.T) {
	const (
		metadata = "more than 4194304 bytes"
		content  = "more than 53477376 bytes"
	)
	list := func(c *api.Client) error {
		_, err := c.ListSkills(context.Background(), nil, skillsctlv1.SkillSource_SKILL_SOURCE_UNSPECIFIED)
		return err
	}
	get := func(c *api.Client) error {
		_, _, err := c.GetSkill(context.Background(), "s")
		return err
	}
	getContent := func(c *api.Client) error {
		_, _, err := c.GetSkillContent(context.Background(), "s", "", "")
		return err
	}
	tests := []struct {
		name     string
		call     func(*api.Client) error
		status   int
		gzip     bool
		redirect bool
		token    string
		want     string
	}{
		{name: "list", call: list, status: 200, want: metadata},
		{name: "skill", call: get, status: 200, gzip: true, want: metadata},
		{name: "content", call: getContent, status: 200, gzip: true, want: content},
		{name: "with a login", call: list, status: 200, gzip: true, token: "t", want: metadata},
		{name: "list redirected to content", call: list, status: 200, gzip: true, redirect: true, want: metadata},
		{name: "error", call: list, status: 500, want: "500"},
		{name: "error for content", call: getContent, status: 500, want: "500"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hungUp := make(chan bool, 1)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				const elsewhere = "/x/skillsctl.v1.RegistryService/GetSkillContent"
				if tt.redirect && r.URL.Path != elsewhere {
					http.Redirect(w, r, elsewhere, http.StatusTemporaryRedirect)
					return
				}
				w.Header().Set("Content-Type", "application/proto")
				if tt.status != 200 {
					w.Header().Set("Content-Type", "application/json")
				}
				var out io.Writer = w
				if tt.gzip {
					w.Header().Set("Content-Encoding", "gzip")
					gw := gzip.NewWriter(w)
					defer func() { _ = gw.Close() }()
					out = gw
				}
				w.WriteHeader(tt.status)
				chunk := []byte(strings.Repeat(" ", 1<<20))
				for range 200 {
					if _, err := out.Write(chunk); err != nil {
						hungUp <- true
						return
					}
				}
				hungUp <- false
			}))
			defer srv.Close()

			err := tt.call(api.NewClient(srv.URL, api.WithToken(tt.token)))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got error %v, want one containing %q", err, tt.want)
			}
			// Compressed, all of it fits in the network buffers.
			if !<-hungUp && !tt.gzip {
				t.Error("the client read the whole response")
			}
		})
	}
}
