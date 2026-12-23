package skillpkg

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func writeFile(t *testing.T, dir, name string, body []byte) {
	t.Helper()
	full := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(full, body, 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}

func TestPackDeterministic(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "SKILL.md", []byte("# skill\n"))
	writeFile(t, dir, "scripts/run.sh", []byte("echo hi\n"))
	writeFile(t, dir, "references/notes.md", []byte("notes\n"))

	a, err := Pack(dir)
	if err != nil {
		t.Fatalf("Pack: %v", err)
	}
	b, err := Pack(dir)
	if err != nil {
		t.Fatalf("Pack 2: %v", err)
	}
	if !bytes.Equal(a, b) {
		t.Fatal("Pack is not deterministic across runs")
	}
}

func TestPackRequiresSkillMd(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "other.md", []byte("x"))
	if _, err := Pack(dir); err == nil {
		t.Fatal("want error for missing SKILL.md")
	}
}

func TestPackRejectsSymlinks(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "SKILL.md", []byte("x"))
	if err := os.Symlink("SKILL.md", filepath.Join(dir, "link")); err != nil {
		t.Skipf("symlink not supported: %v", err)
	}
	if _, err := Pack(dir); err == nil {
		t.Fatal("want error for symlink in source dir")
	}
}

func TestPackOutputValidates(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "SKILL.md", []byte("# x\n"))
	writeFile(t, dir, "a/b.txt", []byte("hello"))

	tgz, err := Pack(dir)
	if err != nil {
		t.Fatalf("Pack: %v", err)
	}
	if err := Validate(tgz, DefaultLimits()); err != nil {
		t.Fatalf("Validate: %v", err)
	}
}

func TestPackDirHiddenFiles(t *testing.T) {
	hidden := map[string]string{
		"SKILL.md": "x", "scripts/run.sh": "x", "scripts/.env": "x", ".env": "x", ".git/config": "x", ".git/objects/ab": "x", "a.b": "x",
	}
	tests := []struct {
		name          string
		includeHidden bool
		files         map[string]string
		symlink       string
		wantFiles     []string
		wantSkipped   []string
		wantErr       bool
	}{
		{
			name: "skipped by default", files: hidden,
			wantFiles:   []string{"SKILL.md", "a.b", "scripts/run.sh"},
			wantSkipped: []string{".env", ".git/", "scripts/.env"},
		},
		{
			name: "included on request", includeHidden: true, files: hidden,
			wantFiles: []string{".env", ".git/config", ".git/objects/ab", "SKILL.md", "a.b", "scripts/.env", "scripts/run.sh"},
		},
		{
			name: "directories without packed files are listed", files: map[string]string{"SKILL.md": "x", "empty/.env": "x", "a/b/c": "x"},
			wantFiles:   []string{"SKILL.md", "a/b/c", "empty/"},
			wantSkipped: []string{"empty/.env"},
		},
		{
			name: "hidden symlink is skipped", files: map[string]string{"SKILL.md": "x"}, symlink: ".link",
			wantFiles: []string{"SKILL.md"}, wantSkipped: []string{".link"},
		},
		{
			name: "hidden symlink is refused on request", includeHidden: true, files: map[string]string{"SKILL.md": "x"}, symlink: ".link",
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// The directory itself may be hidden, as in ~/.claude/skills.
			dir := filepath.Join(t.TempDir(), ".skill")
			for name, body := range tt.files {
				writeFile(t, dir, name, []byte(body))
			}
			if tt.symlink != "" {
				if err := os.Symlink("SKILL.md", filepath.Join(dir, tt.symlink)); err != nil {
					t.Skipf("symlink not supported: %v", err)
				}
			}
			pkg, err := PackDir(dir, tt.includeHidden)
			if (err != nil) != tt.wantErr {
				t.Fatalf("PackDir error = %v, want error = %v", err, tt.wantErr)
			}
			if err != nil {
				return
			}
			if !slices.Equal(pkg.Files, tt.wantFiles) {
				t.Errorf("Files = %q, want %q", pkg.Files, tt.wantFiles)
			}
			if !slices.Equal(pkg.Skipped, tt.wantSkipped) {
				t.Errorf("Skipped = %q, want %q", pkg.Skipped, tt.wantSkipped)
			}
			wantInArchive := slices.DeleteFunc(slices.Clone(tt.wantFiles), func(name string) bool { return strings.HasSuffix(name, "/") })
			if got := filesIn(t, pkg.Content); !slices.Equal(got, wantInArchive) {
				t.Errorf("archive holds %q, want %q", got, wantInArchive)
			}
		})
	}
}

func filesIn(t *testing.T, content []byte) []string {
	t.Helper()
	gr, err := gzip.NewReader(bytes.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for tr := tar.NewReader(gr); ; {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return names
		}
		if err != nil {
			t.Fatal(err)
		}
		if hdr.Typeflag == tar.TypeReg {
			names = append(names, hdr.Name)
		}
	}
}
