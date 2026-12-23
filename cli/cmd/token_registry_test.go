package cmd_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nebari-dev/skillsctl/cli/cmd"
)

// The registry a login belongs to decides whether its token is sent.
func TestSavedLoginIsOnlySentToItsRegistry(t *testing.T) {
	tests := []struct {
		name     string
		registry func(serverURL string) string
		wantSent bool
	}{
		{"same registry", func(u string) string { return u }, true},
		{"different registry", func(string) string { return "https://skills.example.com" }, false},
		{"same host, different port", func(string) string { return "http://127.0.0.1:1" }, false},
		{"saved by an older version", func(string) string { return "" }, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got string
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got = r.Header.Get("Authorization")
				w.Header().Set("Content-Type", "application/proto")
			}))
			defer ts.Close()

			creds := writeCredentials(t, map[string]any{
				"id_token": "saved-token",
				"expiry":   "2099-01-01T00:00:00Z",
				"registry": tt.registry(ts.URL),
			})
			var stderr bytes.Buffer
			root := cmd.NewRootCmd()
			root.SetOut(&bytes.Buffer{})
			root.SetErr(&stderr)
			root.SetArgs([]string{"--api-url", ts.URL, "--credentials-path", creds, "explore"})
			if err := root.Execute(); err != nil {
				t.Fatalf("explore: %v", err)
			}

			if sent := got == "Bearer saved-token"; sent != tt.wantSent {
				t.Errorf("Authorization = %q, want token sent = %v", got, tt.wantSent)
			}
			if told := strings.Contains(stderr.String(), "skillsctl auth login"); told == tt.wantSent {
				t.Errorf("want advice to log in = %v, stderr: %q", !tt.wantSent, stderr.String())
			}
		})
	}
}

// A refresh rewrites the credentials, which must not detach them from their
// registry, and must not happen for a registry they do not belong to.
func TestRefreshKeepsTheRegistry(t *testing.T) {
	tests := []struct {
		name          string
		ownRegistry   bool
		wantRefreshes int
	}{
		{"own registry", true, 1},
		{"different registry", false, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			refreshes := 0
			payload := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"exp":%d}`, time.Now().Add(time.Hour).Unix())))
			idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				refreshes++
				_ = json.NewEncoder(w).Encode(map[string]string{"id_token": "h." + payload + ".s"})
			}))
			defer idp.Close()
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/proto")
			}))
			defer ts.Close()

			registry := "https://skills.example.com"
			if tt.ownRegistry {
				registry = ts.URL
			}
			creds := writeCredentials(t, map[string]any{
				"id_token": "expired", "expiry": "2001-01-01T00:00:00Z", "refresh_token": "r",
				"token_endpoint": idp.URL, "client_id": "c", "registry": registry,
			})
			root := cmd.NewRootCmd()
			root.SetOut(&bytes.Buffer{})
			root.SetErr(&bytes.Buffer{})
			root.SetArgs([]string{"--api-url", ts.URL, "--credentials-path", creds, "explore"})
			if err := root.Execute(); err != nil {
				t.Fatalf("explore: %v", err)
			}

			if refreshes != tt.wantRefreshes {
				t.Errorf("refreshed %d times, want %d", refreshes, tt.wantRefreshes)
			}
			if got := readCredentials(t, creds)["registry"]; got != registry {
				t.Errorf("saved registry = %v, want %q", got, registry)
			}
		})
	}
}

func TestAuthLogin_SavesTheRegistry(t *testing.T) {
	ts := mockFullOIDCServer(t)
	creds := filepath.Join(t.TempDir(), "credentials.json")
	root := cmd.NewRootCmd()
	root.SetOut(&bytes.Buffer{})
	root.SetErr(&bytes.Buffer{})
	root.SetArgs([]string{"--api-url", ts.URL + "/", "--credentials-path", creds, "auth", "login"})
	if err := root.Execute(); err != nil {
		t.Fatalf("login: %v", err)
	}
	if got := readCredentials(t, creds)["registry"]; got != ts.URL {
		t.Errorf("saved registry = %v, want %q", got, ts.URL)
	}
}

func writeCredentials(t *testing.T, fields map[string]any) string {
	t.Helper()
	data, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "credentials.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func readCredentials(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	return fields
}

func TestAuthStatus_ShowsWhichRegistryTheLoginIsFor(t *testing.T) {
	tests := []struct {
		name, registry, want string
	}{
		{"recorded", "https://skills.example.com", "Registry: https://skills.example.com"},
		{"saved by an older version", "", "Run 'skillsctl auth login'"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			creds := writeCredentials(t, map[string]any{
				"id_token": "saved-token", "expiry": "2099-01-01T00:00:00Z", "registry": tt.registry,
			})
			var out bytes.Buffer
			root := cmd.NewRootCmd()
			root.SetOut(&out)
			root.SetErr(&bytes.Buffer{})
			root.SetArgs([]string{"--credentials-path", creds, "auth", "status"})
			if err := root.Execute(); err != nil {
				t.Fatalf("status: %v", err)
			}
			if !strings.Contains(out.String(), tt.want) {
				t.Errorf("want output containing %q, got: %s", tt.want, out.String())
			}
		})
	}
}
