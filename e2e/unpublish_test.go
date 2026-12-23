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
	run(false, "1.2.0 is the same version", "publish", "--dir", dir, "--version", "v1.2.0")
}

func TestUnpublishSkill(t *testing.T) {
	r := newRunner(t)
	name := skillName(t, "unpublish-skill")
	for _, version := range []string{"1.0.0", "1.1.0"} {
		testutil.PublishSkill(t, r, name, version, testutil.SkillMd(name, "Content of "+version))
	}
	listed := func() bool {
		t.Helper()
		res := r.Run("explore")
		if res.ExitCode != 0 {
			t.Fatalf("explore: %s", res.Stderr)
		}
		return strings.Contains(res.Stdout, name)
	}
	if !listed() {
		t.Fatal("the skill is not listed before unpublishing")
	}

	// A script with an empty variable must not remove everything.
	if res := r.Run("unpublish", name+"@", "--yes"); res.ExitCode == 0 || !listed() {
		t.Fatalf("an empty version was accepted: %s", res.Stdout)
	}
	if res := r.Run("unpublish", name, "--yes"); res.ExitCode != 0 {
		t.Fatalf("unpublish: %s", res.Stderr)
	}
	if listed() {
		t.Error("the skill is still listed")
	}
	for _, target := range []string{name, name + "@1.0.0", name + "@1.1.0"} {
		if res := r.Run("install", target); res.ExitCode == 0 || !strings.Contains(res.Stderr, "was unpublished") {
			t.Errorf("install %s: exit %d, %s", target, res.ExitCode, res.Stderr)
		}
	}

	testutil.PublishSkill(t, r, name, "1.2.0", testutil.SkillMd(name, "New content"))
	if !listed() {
		t.Error("the skill is not listed after publishing a new version")
	}
	if res := r.Run("install", name); res.ExitCode != 0 || !strings.Contains(res.Stdout, name+"@1.2.0") {
		t.Errorf("install after publishing again: %s%s", res.Stdout, res.Stderr)
	}
}
