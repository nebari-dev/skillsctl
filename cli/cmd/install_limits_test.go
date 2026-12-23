package cmd_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/nebari-dev/skillsctl/cli/cmd"
	skillsctlv1 "github.com/nebari-dev/skillsctl/gen/go/skillsctl/v1"
)

// The registry decides what it sends, so it must not be able to turn off the
// limits that protect the user's disk and memory.
func TestInstall_RegistryCannotTurnOffLimits(t *testing.T) {
	const mib = 1 << 20
	skillMd := []byte("---\nname: my-skill\ndescription: d\n---\n")
	tests := []struct {
		name    string
		limits  string
		content func(t *testing.T) []byte
		wantErr string // empty means the skill is installed
	}{
		{"above the default, below the ceiling", `{}`, func(t *testing.T) []byte { return zeroFileArchive(t, skillMd, 2*mib) }, ""},
		{"file above the ceiling", `{}`, func(t *testing.T) []byte { return zeroFileArchive(t, skillMd, 51*mib) }, "per-file limit"},
		{"limits set very high", `{"MaxFileBytes":1099511627776,"MaxTotalBytes":1099511627776}`, func(t *testing.T) []byte { return zeroFileArchive(t, skillMd, 51*mib) }, "per-file limit"},
		{"single file above the limit", `{"MaxFileBytes":10}`, func(*testing.T) []byte { return skillMd }, "the limit is 10"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			msg, err := proto.Marshal(&skillsctlv1.GetSkillContentResponse{
				Content: tt.content(t),
				Version: &skillsctlv1.SkillVersion{Version: "1.0.0"},
			})
			if err != nil {
				t.Fatal(err)
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/limits" {
					_, _ = io.WriteString(w, tt.limits)
					return
				}
				w.Header().Set("Content-Type", "application/proto")
				_, _ = w.Write(msg)
			}))
			defer srv.Close()

			dir := t.TempDir()
			root := cmd.NewRootCmd()
			root.SetOut(io.Discard)
			root.SetErr(io.Discard)
			root.SetArgs([]string{
				"install", "my-skill", "--skills-dir", dir, "--api-url", srv.URL,
				"--credentials-path", filepath.Join(dir, "none.json"),
			})
			err = root.Execute()
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("install: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("got error %v, want one containing %q", err, tt.wantErr)
			}
			if left, _ := os.ReadDir(dir); len(left) > 0 {
				t.Errorf("files were left behind: %v", left)
			}
		})
	}
}

// zeroFileArchive packs SKILL.md and a file of size zero bytes, which compresses
// to almost nothing. Above 2 MiB only the file's header is written, which is
// enough for it to be refused.
func zeroFileArchive(t *testing.T, skillMd []byte, size int) []byte {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	for _, f := range []struct {
		name string
		size int
		body []byte
	}{{"SKILL.md", len(skillMd), skillMd}, {"big", size, make([]byte, min(size, 2<<20))}} {
		if err := tw.WriteHeader(&tar.Header{Name: f.name, Mode: 0o644, Size: int64(f.size), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(f.body); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Flush(); err != nil && size <= 2<<20 {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// Published versions cannot be changed, so publish refuses what install would.
func TestPublish_RefusesWhatInstallRefuses(t *testing.T) {
	skill := t.TempDir()
	for name, body := range map[string][]byte{
		"SKILL.md": []byte("---\nname: my-skill\ndescription: d\n---\n"),
		"big":      make([]byte, 11),
	} {
		if err := os.WriteFile(filepath.Join(skill, name), body, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/limits" {
			t.Errorf("unexpected request to %s", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"MaxFiles":1}`)
	}))
	defer srv.Close()

	root := cmd.NewRootCmd()
	root.SetOut(io.Discard)
	root.SetErr(io.Discard)
	root.SetArgs([]string{
		"publish", "--dir", skill, "--version", "1.0.0", "--api-url", srv.URL,
		"--credentials-path", filepath.Join(t.TempDir(), "none.json"),
	})
	if err := root.Execute(); err == nil || !strings.Contains(err.Error(), "too many files (limit 1)") {
		t.Errorf("got error %v, want too many files", err)
	}
}
