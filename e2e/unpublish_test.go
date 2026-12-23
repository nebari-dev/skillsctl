//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nebari-dev/skillsctl/e2e/testutil"
)

func TestUnpublishVersion(t *testing.T) {
	r := newRunner(t)
	name := skillName(t, "unpublish-version")
	for _, version := range []string{"1.1.0", "1.2.0"} {
		testutil.PublishSkill(t, r, name, version, testutil.SkillMd(name, "Content of "+version))
	}

	run := func(wantOK bool, wantText string, args ...string) {
		t.Helper()
		res := r.Run(args...)
		if (res.ExitCode == 0) != wantOK || !strings.Contains(res.Stdout+res.Stderr, wantText) {
			t.Fatalf("%v: exit %d, want success = %v and %q\nstdout: %s\nstderr: %s",
				args, res.ExitCode, wantOK, wantText, res.Stdout, res.Stderr)
		}
	}
	// The input is not a terminal, or is the null device.
	run(false, "nothing was unpublished", "unpublish", name+"@1.2.0")
	run(true, "Installed "+name+"@1.2.0", "install", name)

	run(true, "Unpublished "+name+"@1.2.0.", "unpublish", name+"@1.2.0", "--yes", "--reason", "contained a key")
	run(false, name+"@1.2.0 was unpublished: contained a key", "install", name+"@1.2.0")
	run(false, "was unpublished: contained a key", "unpublish", name+"@1.2.0", "--yes")
	run(true, "contained a key", "explore", "show", name)

	run(true, "Installed "+name+"@1.1.0", "install", name, "--force")
	installed, err := os.ReadFile(filepath.Join(r.SkillsDir, name, "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(installed), "Content of 1.1.0") {
		t.Errorf("installed %q", installed)
	}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(testutil.SkillMd(name, "again")), 0o600); err != nil {
		t.Fatal(err)
	}
	run(false, "already exists", "publish", "--dir", dir, "--version", "1.2.0")
}
