package cmd_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/nebari-dev/skillsctl/cli/cmd"
	cliauth "github.com/nebari-dev/skillsctl/cli/internal/auth"
)

func TestLogoutRevokes(t *testing.T) {
	const kept = "A copy of it keeps working until it expires."
	tests := []struct {
		name        string
		noRefresh   bool   // the provider gave no refresh token
		endpoint    string // default: the test provider
		status      int
		redirect    bool
		wantRequest bool
		wantWarning string
	}{
		{name: "revoked", status: http.StatusOK, wantRequest: true},
		{name: "provider fails", status: http.StatusServiceUnavailable, wantRequest: true, wantWarning: "503"},
		{name: "provider refuses", status: http.StatusBadRequest, wantRequest: true, wantWarning: "400"},
		{name: "provider redirects elsewhere", redirect: true, wantRequest: true, wantWarning: "redirected"},
		{name: "provider cannot be reached", endpoint: "http://127.0.0.1:1/revoke", wantWarning: "127.0.0.1:1"},
		{name: "plain http", endpoint: "http://idp.example.com/revoke", wantWarning: "https"},
		{name: "no revocation endpoint", endpoint: "none", wantWarning: "revocation endpoint"},
		{name: "no refresh token", noRefresh: true, status: http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "credentials.json")
			elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				t.Error("the token was sent to another host")
			}))
			defer elsewhere.Close()
			var got url.Values
			idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if err := r.ParseForm(); err != nil {
					t.Error(err)
				}
				got = r.PostForm
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Error("the local credentials still exist while the provider is asked")
				}
				if tt.redirect {
					http.Redirect(w, r, elsewhere.URL, http.StatusTemporaryRedirect)
					return
				}
				w.WriteHeader(tt.status)
			}))
			defer idp.Close()

			tok := &cliauth.CachedToken{IDToken: authTestJWT, Expiry: cliauth.FarFuture(), RefreshToken: "secret-refresh",
				TokenEndpoint: idp.URL + "/token", ClientID: "cli", RevocationEndpoint: idp.URL + "/revoke"}
			switch tt.endpoint {
			case "":
			case "none":
				tok.RevocationEndpoint = ""
			default:
				tok.RevocationEndpoint = tt.endpoint
			}
			if tt.noRefresh {
				tok.RefreshToken = ""
			}
			if err := cliauth.SaveToken(path, tok); err != nil {
				t.Fatal(err)
			}

			var stdout, stderr bytes.Buffer
			root := cmd.NewRootCmd()
			root.SetOut(&stdout)
			root.SetErr(&stderr)
			root.SetArgs([]string{"auth", "logout", "--credentials-path", path})
			if err := root.Execute(); err != nil {
				t.Fatal(err)
			}
			if stdout.String() != "Logged out\n" {
				t.Errorf("stdout = %q", stdout.String())
			}
			if tt.wantWarning == "" && stderr.Len() > 0 {
				t.Errorf("stderr = %q", stderr.String())
			}
			if tt.wantWarning != "" && (!strings.Contains(stderr.String(), tt.wantWarning) || !strings.Contains(stderr.String(), kept)) {
				t.Errorf("stderr = %q, want %q and %q", stderr.String(), tt.wantWarning, kept)
			}
			if strings.Contains(stderr.String(), "secret-refresh") {
				t.Errorf("the token is in the output: %q", stderr.String())
			}
			var want url.Values
			if tt.wantRequest {
				want = url.Values{"token": {"secret-refresh"}, "token_type_hint": {"refresh_token"}, "client_id": {"cli"}}
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("request = %v, want %v", got, want)
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Error("the credentials file still exists")
			}
		})
	}
}

// Login saves where to revoke the token, but only if that is at the provider.
func TestLoginSavesRevocationEndpoint(t *testing.T) {
	tests := []struct {
		name, endpoint string // SELF is replaced by the provider
		want           string
	}{
		{name: "same origin", endpoint: "SELF/revoke", want: "SELF/revoke"},
		{name: "none"},
		{name: "another host", endpoint: "https://evil.example.com/revoke"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			real := mockFullOIDCServer(t)
			var ts *httptest.Server
			ts = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/auth/config":
					_ = json.NewEncoder(w).Encode(map[string]any{"enabled": true, "issuer_url": ts.URL, "client_id": "cli"})
				case "/.well-known/openid-configuration":
					_ = json.NewEncoder(w).Encode(map[string]string{
						"device_authorization_endpoint": ts.URL + "/device",
						"token_endpoint":                ts.URL + "/token",
						"revocation_endpoint":           strings.ReplaceAll(tt.endpoint, "SELF", ts.URL),
					})
				default:
					real.Config.Handler.ServeHTTP(w, r)
				}
			}))
			defer ts.Close()
			path := filepath.Join(t.TempDir(), "credentials.json")
			root := cmd.NewRootCmd()
			root.SetOut(&bytes.Buffer{})
			root.SetErr(&bytes.Buffer{})
			root.SetArgs([]string{"auth", "login", "--api-url", ts.URL, "--credentials-path", path})
			if err := root.Execute(); err != nil {
				t.Fatal(err)
			}
			tok, err := cliauth.LoadToken(path)
			if err != nil || tok == nil {
				t.Fatalf("token = %v, %v", tok, err)
			}
			if want := strings.ReplaceAll(tt.want, "SELF", ts.URL); tok.RevocationEndpoint != want {
				t.Errorf("revocation endpoint = %q, want %q", tok.RevocationEndpoint, want)
			}
		})
	}
}
