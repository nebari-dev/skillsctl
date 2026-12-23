//go:build unix

package cmd_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/nebari-dev/skillsctl/cli/cmd"
	"github.com/nebari-dev/skillsctl/cli/internal/auth"
)

// Another command can rewrite the credentials file at any moment. The login
// that is checked against the registry must be the one that is sent.
func TestLoginReplacedWhileReading(t *testing.T) {
	tests := []struct {
		name      string
		firstRead func(registry string) []byte
	}{
		{"file is empty", func(string) []byte { return nil }},
		{"file holds a login for this registry", func(registry string) []byte {
			return loginJSON(t, "token-for-this-registry", registry)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got = append(got, r.Header.Get("Authorization"))
				w.WriteHeader(http.StatusInternalServerError)
			}))
			defer srv.Close()

			dir := t.TempDir()
			path := filepath.Join(dir, "credentials.json")
			replacement := filepath.Join(dir, "replacement.json")
			if err := os.WriteFile(replacement, loginJSON(t, "token-for-another-registry", "https://other.example.com"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := syscall.Mkfifo(path, 0o600); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() {
				// Opening blocks until the command starts its first read.
				f, err := os.OpenFile(path, os.O_WRONLY, 0)
				if err != nil {
					done <- err
					return
				}
				err = os.Rename(replacement, path)
				_, _ = f.Write(tt.firstRead(srv.URL))
				_ = f.Close()
				done <- err
			}()

			root := cmd.NewRootCmd()
			root.SetArgs([]string{"explore", "--api-url", srv.URL, "--credentials-path", path})
			_ = root.Execute() // the server always fails, only the header matters
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if len(got) == 0 {
				t.Fatal("the server got no request")
			}
			for _, h := range got {
				if h == "Bearer token-for-another-registry" {
					t.Error("another registry's token was sent")
				}
			}
		})
	}
}

func loginJSON(t *testing.T, token, registry string) []byte {
	t.Helper()
	data, err := json.Marshal(auth.CachedToken{IDToken: token, Expiry: time.Now().Add(time.Hour), Registry: registry})
	if err != nil {
		t.Fatal(err)
	}
	return data
}
