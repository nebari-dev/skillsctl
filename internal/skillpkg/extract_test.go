package skillpkg

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExtractRoundTrip(t *testing.T) {
	src := t.TempDir()
	writeFile(t, src, "SKILL.md", []byte("# x\n"))
	writeFile(t, src, "scripts/run.sh", []byte("echo\n"))
	writeFile(t, src, "references/notes/a.md", []byte("a\n"))

	tgz, err := Pack(src)
	if err != nil {
		t.Fatalf("Pack: %v", err)
	}

	dst := filepath.Join(t.TempDir(), "out")
	if err := Extract(tgz, dst, DefaultLimits()); err != nil {
		t.Fatalf("Extract: %v", err)
	}

	for _, rel := range []string{"SKILL.md", "scripts/run.sh", "references/notes/a.md"} {
		got, err := os.ReadFile(filepath.Join(dst, rel))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		want, _ := os.ReadFile(filepath.Join(src, rel))
		if string(got) != string(want) {
			t.Errorf("%s: got %q want %q", rel, got, want)
		}
	}
}

func TestExtractRefusesExistingDest(t *testing.T) {
	src := t.TempDir()
	writeFile(t, src, "SKILL.md", []byte("x"))
	tgz, _ := Pack(src)

	dst := t.TempDir() // exists
	err := Extract(tgz, dst, DefaultLimits())
	if err == nil {
		t.Fatal("want error when destination already exists")
	}
}

func TestExtractValidates(t *testing.T) {
	// Build a tarball with a symlink and verify Extract refuses it.
	tgz := buildTarGz(t, []tarEntry{
		{name: "SKILL.md", mode: 0o644, body: []byte("x")},
		{name: "link", typeflag: 0x32 /* tar.TypeSymlink */, linkname: "SKILL.md"},
	})
	dst := filepath.Join(t.TempDir(), "out")
	if err := Extract(tgz, dst, DefaultLimits()); err == nil {
		t.Fatal("want error for symlink entry")
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Fatalf("dst should not exist, got err=%v", err)
	}
}

func TestPackExtract_ExecutableBit(t *testing.T) {
	tests := []struct {
		name    string
		srcMode os.FileMode
		want    os.FileMode
	}{
		{name: "plain file", srcMode: 0o644, want: 0o600},
		{name: "executable", srcMode: 0o755, want: 0o700},
		{name: "owner-only executable", srcMode: 0o700, want: 0o700},
		{name: "executable by others but not the owner", srcMode: 0o655, want: 0o600},
		{name: "group and world writable", srcMode: 0o777, want: 0o700},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := t.TempDir()
			writeFile(t, src, "SKILL.md", []byte("x"))
			writeFile(t, src, "scripts/run.sh", []byte("#!/bin/sh\n"))
			if err := os.Chmod(filepath.Join(src, "scripts/run.sh"), tt.srcMode); err != nil {
				t.Fatal(err)
			}
			tgz, err := Pack(src)
			if err != nil {
				t.Fatalf("Pack: %v", err)
			}
			dst := filepath.Join(t.TempDir(), "out")
			if err := Extract(tgz, dst, DefaultLimits()); err != nil {
				t.Fatalf("Extract: %v", err)
			}
			info, err := os.Stat(filepath.Join(dst, "scripts/run.sh"))
			if err != nil {
				t.Fatal(err)
			}
			if got := info.Mode(); got != tt.want {
				t.Errorf("installed mode = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestExtract_DropsSpecialBits(t *testing.T) {
	tgz := buildTarGz(t, []tarEntry{
		{name: "SKILL.md", mode: 0o644, body: []byte("x")},
		{name: "run", mode: 0o7777, body: []byte("x")},
	})
	dst := filepath.Join(t.TempDir(), "out")
	if err := Extract(tgz, dst, DefaultLimits()); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dst, "run"))
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode(); got != 0o700 {
		t.Errorf("installed mode = %v, want -rwx------", got)
	}
}

func TestReplace(t *testing.T) {
	src := t.TempDir()
	writeFile(t, src, "SKILL.md", []byte("new"))
	good, err := Pack(src)
	if err != nil {
		t.Fatal(err)
	}
	bad := buildTarGz(t, []tarEntry{{name: "other.md", mode: 0o644, body: []byte("x")}})

	tests := []struct {
		name     string
		tarball  []byte
		existing bool
		wantErr  bool
		want     map[string]string // files expected in the destination
	}{
		{name: "replaces the whole directory", tarball: good, existing: true, want: map[string]string{"SKILL.md": "new"}},
		{name: "installs when nothing exists", tarball: good, want: map[string]string{"SKILL.md": "new"}},
		{name: "invalid package keeps the existing install", tarball: bad, existing: true, wantErr: true, want: map[string]string{"SKILL.md": "old", "local.md": "mine"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parent := t.TempDir()
			dst := filepath.Join(parent, "out")
			if tt.existing {
				writeFile(t, dst, "SKILL.md", []byte("old"))
				writeFile(t, dst, "local.md", []byte("mine"))
			}

			err := Replace(tt.tarball, dst, DefaultLimits())
			if (err != nil) != tt.wantErr {
				t.Fatalf("Replace error = %v, wantErr %v", err, tt.wantErr)
			}

			entries, err := os.ReadDir(dst)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != len(tt.want) {
				t.Errorf("destination has %d entries, want %d", len(entries), len(tt.want))
			}
			for name, body := range tt.want {
				got, err := os.ReadFile(filepath.Join(dst, name))
				if err != nil || string(got) != body {
					t.Errorf("%s = %q (%v), want %q", name, got, err, body)
				}
			}
			siblings, err := os.ReadDir(parent)
			if err != nil {
				t.Fatal(err)
			}
			if len(siblings) != 1 {
				t.Errorf("temporary directories left behind: %v", siblings)
			}
		})
	}
}
