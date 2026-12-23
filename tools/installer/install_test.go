// Package installer tests install.sh with fake downloads.
package installer

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fakeCurl "downloads" from $FAKE_RELEASE, and fakeGH plays the GitHub CLI.
const (
	fakeCurl = `#!/bin/sh
case "$*" in
  *releases/latest*) echo '"tag_name": "v1.2.3"' ;;
  *checksums.txt*) cp "$FAKE_RELEASE/checksums.txt" "$4" ;;
  *) cp "$FAKE_RELEASE/archive.tar.gz" "$4" ;;
esac
`
	fakeGH = `#!/bin/sh
echo "$*" >> "$FAKE_RELEASE/gh.log"
case "$1 $2" in
  "auth token") [ "$*" = "auth token --hostname github.com" ] || exit 9; exit "$FAKE_GH_AUTH" ;;
  "attestation verify")
    [ "$FAKE_GH_OLD" = 0 ] || { echo 'unknown command "attestation" for "gh"' >&2; exit 1; }
    if [ "$3" = --help ]; then cat "$FAKE_RELEASE/gh.help"; exit 0; fi
    echo "gh says no" >&2; exit "$FAKE_GH_VERIFY" ;;
esac
exit 9
`
	// Versions 2.49 to 2.67 have the command, but not all flags.
	helpWithFlags    = "      --hostname string\n      --source-ref string\n"
	helpWithoutFlags = "      --hostname string\n"
)

func TestInstall(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("install.sh is not for Windows")
	}
	const verified, notChecked, noProof = "Verified", "Not checked who built", "Could not verify who built"
	tests := []struct {
		name        string
		noGH        bool
		noSourceRef bool
		gh          [3]string // exit codes of auth token, any attestation command, and attestation verify
		env         string
		badChecksum bool
		wantFail    bool
		wantOutput  string
		wantVerify  bool
	}{
		{name: "verified", gh: [3]string{"0", "0", "0"}, wantOutput: verified, wantVerify: true},
		{name: "verification fails", gh: [3]string{"0", "0", "1"}, wantFail: true, wantOutput: noProof, wantVerify: true},
		{name: "verification fails but is skipped", gh: [3]string{"0", "0", "1"}, env: "SKILLSCTL_SKIP_ATTESTATION=1", wantOutput: notChecked},
		{name: "not logged in", gh: [3]string{"1", "0", "4"}, wantOutput: notChecked},
		{name: "gh without attestations", gh: [3]string{"0", "1", "1"}, wantOutput: notChecked},
		{name: "gh without --source-ref", gh: [3]string{"0", "0", "1"}, noSourceRef: true, wantOutput: notChecked},
		{name: "no gh", noGH: true, wantOutput: notChecked},
		{name: "wrong checksum", gh: [3]string{"0", "0", "0"}, badChecksum: true, wantFail: true, wantOutput: "Checksum mismatch"},
	}
	for _, tt := range tests {
		for _, version := range []string{"", "1.2.3", "v1.2.3"} {
			t.Run(tt.name+" "+version, func(t *testing.T) {
				dir := t.TempDir()
				bin, release, target := filepath.Join(dir, "bin"), filepath.Join(dir, "release"), filepath.Join(dir, "target")
				for _, d := range []string{bin, release, target} {
					if err := os.Mkdir(d, 0o700); err != nil {
						t.Fatal(err)
					}
				}
				write := func(path, content string) {
					t.Helper()
					if err := os.WriteFile(path, []byte(content), 0o700); err != nil { //nolint:gosec // these are programs
						t.Fatal(err)
					}
				}
				write(filepath.Join(bin, "curl"), fakeCurl)
				if !tt.noGH {
					write(filepath.Join(bin, "gh"), fakeGH)
				}
				// Only link the tools the script needs, so that a real gh is not found.
				for _, tool := range []string{"sh", "uname", "tr", "grep", "sed", "mktemp", "rm", "cp", "awk", "tar", "gzip", "mv", "mkdir", "cat", "sha256sum", "shasum", "perl"} {
					if path, err := exec.LookPath(tool); err == nil {
						if err := os.Symlink(path, filepath.Join(bin, tool)); err != nil {
							t.Fatal(err)
						}
					}
				}
				help := helpWithFlags
				if tt.noSourceRef {
					help = helpWithoutFlags
				}
				write(filepath.Join(release, "gh.help"), help)
				write(filepath.Join(release, "skillsctl"), "#!/bin/sh\necho skillsctl version 1.2.3\n")
				archive := filepath.Join(release, "archive.tar.gz")
				if out, err := exec.Command("tar", "-czf", archive, "-C", release, "skillsctl").CombinedOutput(); err != nil { //nolint:gosec // paths are from the test
					t.Fatalf("%v: %s", err, out)
				}
				content, err := os.ReadFile(archive) //nolint:gosec // path is from the test
				if err != nil {
					t.Fatal(err)
				}
				sum := sha256.Sum256(content)
				if tt.badChecksum {
					sum[0]++
				}
				name := fmt.Sprintf("skillsctl_1.2.3_%s_%s.tar.gz", runtime.GOOS, runtime.GOARCH)
				write(filepath.Join(release, "checksums.txt"), fmt.Sprintf("%x  %s\n", sum, name))

				script := exec.Command(filepath.Join(bin, "sh"), "../../install.sh") //nolint:gosec // path is from the test
				script.Env = []string{"PATH=" + bin, "HOME=" + dir, "INSTALL_DIR=" + target, "FAKE_RELEASE=" + release, "SKILLSCTL_VERSION=" + version,
					"FAKE_GH_AUTH=" + tt.gh[0], "FAKE_GH_OLD=" + tt.gh[1], "FAKE_GH_VERIFY=" + tt.gh[2], tt.env}
				out, err := script.CombinedOutput()
				if (err != nil) != tt.wantFail {
					t.Fatalf("error = %v, want one: %v\n%s", err, tt.wantFail, out)
				}
				if !strings.Contains(string(out), tt.wantOutput) {
					t.Errorf("output does not contain %q:\n%s", tt.wantOutput, out)
				}
				if _, err := os.Stat(filepath.Join(target, "skillsctl")); (err == nil) == tt.wantFail {
					t.Errorf("installed: %v, want %v", err == nil, !tt.wantFail)
				}
				log, _ := os.ReadFile(filepath.Join(release, "gh.log")) //nolint:gosec // path is from the test
				var verify string
				for line := range strings.Lines(string(log)) {
					if strings.HasPrefix(line, "attestation verify") && !strings.Contains(line, "--help") {
						verify = line
					}
				}
				if (verify != "") != tt.wantVerify {
					t.Fatalf("verify = %q, want a call: %v", verify, tt.wantVerify)
				}
				for _, arg := range []string{name, "--hostname github.com", "--repo nebari-dev/skillsctl", "--signer-workflow nebari-dev/skillsctl/.github/workflows/release.yml", "--source-ref refs/tags/v1.2.3"} {
					if verify != "" && !strings.Contains(verify, arg) {
						t.Errorf("verify is missing %q: %s", arg, verify)
					}
				}
			})
		}
	}
}
