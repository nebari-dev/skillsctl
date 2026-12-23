//go:build e2e

package e2e

import (
	"strings"
	"testing"

	"github.com/nebari-dev/skillsctl/e2e/testutil"
)

func TestInstallCount(t *testing.T) {
	r := newRunner(t)
	name := skillName(t, "install-count")
	testutil.PublishSkill(t, r, name, "1.0.0", testutil.SkillMd(name, "Content"))

	run := func(args ...string) string {
		t.Helper()
		res := r.Run(args...)
		if res.ExitCode != 0 {
			t.Fatalf("%v: exit %d: %s", args, res.ExitCode, res.Stderr)
		}
		return res.Stdout
	}
	if out := run("explore", "show", name); strings.Contains(out, "Installs:") {
		t.Errorf("a new skill shows installs:\n%s", out)
	}
	run("install", name)
	run("install", name+"@1.0.0", "--force")
	run("explore", "show", name, "--verbose")
	if out := run("explore", "show", name); !strings.Contains(out, "Installs:    2\n") {
		t.Errorf("want 2 installs:\n%s", out)
	}
	for line := range strings.Lines(run("explore")) {
		if fields := strings.Fields(line); len(fields) > 1 && fields[1] == name && fields[len(fields)-1] != "2" {
			t.Errorf("explore line = %q, want 2 installs", line)
		}
	}
}
