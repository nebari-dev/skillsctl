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
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/nebari-dev/skillsctl/cli/cmd"
	cliauth "github.com/nebari-dev/skillsctl/cli/internal/auth"
)

func TestLogoutRevokes(t *testing.T) {
	const kept = "A copy of it could keep working until it expires."
	tests := []struct {
		name        string
		noRefresh   bool   // the provider gave no refresh token
		endpoint    string // default: the test provider
		status      int
		redirect    int  // status of a redirect to another host
		sameHost    bool // redirect to a page on the same host instead
		expired     bool // the ID token
		wantRequest bool
		wantWarning string
	}{
		{name: "revoked", status: http.StatusOK, wantRequest: true},
		{name: "provider fails", status: http.StatusServiceUnavailable, wantRequest: true, wantWarning: "503"},
		{name: "provider refuses", status: http.StatusBadRequest, wantRequest: true, wantWarning: "400"},
		{name: "provider redirects elsewhere", redirect: http.StatusTemporaryRedirect, wantRequest: true, wantWarning: "redirected"},
		{name: "provider redirects to a web page", redirect: http.StatusFound, sameHost: true, wantRequest: true, wantWarning: "redirected"},
		{name: "expired ID token", status: http.StatusOK, expired: true, wantRequest: true},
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
				if r.URL.Path != "/revoke" {
					return // a web page
				}
				if err := r.ParseForm(); err != nil {
					t.Error(err)
				}
				got = r.PostForm
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Error("the local credentials still exist while the provider is asked")
				}
				if tt.redirect != 0 {
					target := elsewhere.URL
					if tt.sameHost {
						target = "/login"
					}
					http.Redirect(w, r, target, tt.redirect)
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
			if tt.expired {
				tok.Expiry = time.Now().Add(-time.Hour)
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

func TestLogoutUnusableFile(t *testing.T) {
	const warning = "could not read the saved login"
	tests := []struct {
		name         string
		content      string // empty: no file
		readOnly     bool   // the directory
		parentIsFile bool
		wantErr      bool
		wantWarning  string
	}{
		{name: "no file"},
		{name: "parent is a file", parentIsFile: true},
		{name: "not JSON", content: "{", wantWarning: warning},
		{name: "no ID token", content: `{"refresh_token":"secret-refresh"}`, wantWarning: warning},
		{name: "cannot be deleted", content: `{"id_token":"x","refresh_token":"r","client_id":"c","revocation_endpoint":"IDP"}`, readOnly: true, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "credentials.json")
			revoked := false
			idp := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { revoked = true }))
			defer idp.Close()
			if tt.parentIsFile {
				if err := os.WriteFile(path, nil, 0o600); err != nil {
					t.Fatal(err)
				}
				path = filepath.Join(path, "credentials.json")
			}
			if tt.content != "" {
				if err := os.WriteFile(path, []byte(strings.ReplaceAll(tt.content, "IDP", idp.URL)), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if tt.readOnly {
				if os.Geteuid() == 0 || runtime.GOOS == "windows" {
					t.Skip("cannot make a directory read-only")
				}
				if err := os.Chmod(dir, 0o500); err != nil { //nolint:gosec // a directory needs the x bit
					t.Fatal(err)
				}
				defer func() { _ = os.Chmod(dir, 0o700) }() //nolint:gosec // as above
			}
			var stdout, stderr bytes.Buffer
			root := cmd.NewRootCmd()
			root.SetOut(&stdout)
			root.SetErr(&stderr)
			root.SetArgs([]string{"auth", "logout", "--credentials-path", path})
			err := root.Execute()
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, want one: %v", err, tt.wantErr)
			}
			if got := stdout.String() == "Logged out\n"; got == tt.wantErr {
				t.Errorf("stdout = %q", stdout.String())
			}
			if tt.wantErr {
				if !revoked {
					t.Error("the refresh token was not revoked")
				}
				return
			}
			if !strings.Contains(stderr.String(), tt.wantWarning) || (tt.wantWarning == "" && stderr.Len() > 0) {
				t.Errorf("stderr = %q, want %q", stderr.String(), tt.wantWarning)
			}
			if _, err := os.Stat(path); err == nil {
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
