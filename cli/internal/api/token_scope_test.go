package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nebari-dev/skillsctl/cli/internal/api"
)

// The token must only ever reach the registry the client was built for.
func TestClient_TokenIsNotSentAcrossRedirects(t *testing.T) {
	tests := []struct {
		name   string
		status int
	}{
		{"302 becomes a GET", http.StatusFound},
		{"307 repeats the POST", http.StatusTemporaryRedirect},
		{"308 repeats the POST", http.StatusPermanentRedirect},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var reached bool
			var leaked string
			other := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				reached = true
				leaked = r.Header.Get("Authorization")
			}))
			defer other.Close()

			registry := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, other.URL+r.URL.Path, tt.status)
			}))
			defer registry.Close()

			client := api.NewClient(registry.URL, api.WithToken("secret"))
			_, err := client.ListSkills(context.Background(), nil, 0)

			if leaked != "" {
				t.Errorf("other host received Authorization %q", leaked)
			}
			if reached {
				t.Error("request was sent to the other host")
			}
			if err == nil || !strings.Contains(err.Error(), other.URL) {
				t.Errorf("error should name the redirect target %s, got %v", other.URL, err)
			}
		})
	}
}

func TestClient_TokenSurvivesSameOriginRedirect(t *testing.T) {
	var got string
	registry := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/moved") {
			http.Redirect(w, r, "/moved"+r.URL.Path, http.StatusTemporaryRedirect)
			return
		}
		got = r.Header.Get("Authorization")
	}))
	defer registry.Close()

	client := api.NewClient(registry.URL, api.WithToken("secret"))
	_, _ = client.ListSkills(context.Background(), nil, 0)

	if got != "Bearer secret" {
		t.Errorf("Authorization = %q, want the token to be kept within the registry", got)
	}
}

func TestClient_TokenRequiresHTTPS(t *testing.T) {
	// Nothing resolves this name, so a different error means a request was tried.
	client := api.NewClient("http://registry.invalid", api.WithToken("secret"))
	_, err := client.ListSkills(context.Background(), nil, 0)
	if err == nil || !strings.Contains(err.Error(), "https") {
		t.Errorf("want an error asking for https, got %v", err)
	}
}
