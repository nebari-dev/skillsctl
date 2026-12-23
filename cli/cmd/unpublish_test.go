package cmd_test

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/nebari-dev/skillsctl/cli/cmd"
	"github.com/nebari-dev/skillsctl/cli/internal/testutil"
	skillsctlv1 "github.com/nebari-dev/skillsctl/gen/go/skillsctl/v1"
)

func runWithInput(url string, in io.Reader, args ...string) (stdout, stderr string, err error) {
	var out, errOut bytes.Buffer
	root := cmd.NewRootCmd()
	root.SetIn(in)
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetArgs(append(args, "--api-url", url))
	err = root.Execute()
	return out.String(), errOut.String(), err
}

func TestUnpublishConfirmation(t *testing.T) {
	const question = "Unpublish my-skill@1.2.0? This can't be undone. [y/N] "
	notATerminal, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = notATerminal.Close() }()
	pipe, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = pipe.Close() }()
	_, _ = w.WriteString("y\n")
	_ = w.Close()

	tests := []struct {
		name      string
		in        io.Reader
		args      []string
		wantAsked bool
		wantSent  bool
		wantErr   string
	}{
		{name: "y", in: strings.NewReader("y\n"), wantAsked: true, wantSent: true},
		{name: "YES", in: strings.NewReader("YES\r\n"), wantAsked: true, wantSent: true},
		{name: "n", in: strings.NewReader("n\n"), wantAsked: true, wantErr: "nothing was unpublished"},
		{name: "enter", in: strings.NewReader("\n"), wantAsked: true, wantErr: "nothing was unpublished"},
		{name: "something else", in: strings.NewReader("yesterday\n"), wantAsked: true, wantErr: "nothing was unpublished"},
		{name: "end of input", in: strings.NewReader(""), wantAsked: true, wantErr: "nothing was unpublished"},
		{name: "half an answer", in: strings.NewReader("y"), wantAsked: true, wantErr: "nothing was unpublished"},
		{name: "null device", in: notATerminal, wantAsked: true, wantErr: "nothing was unpublished"},
		{name: "a pipe", in: pipe, wantErr: "--yes"},
		{name: "--yes", in: strings.NewReader(""), args: []string{"--yes"}, wantSent: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stub := &testutil.StubRegistryService{}
			ts := testutil.NewStubServerFrom(t, stub)
			args := append([]string{"unpublish", "my-skill@1.2.0", "--reason", "contained a key"}, tt.args...)
			stdout, stderr, err := runWithInput(ts.URL, tt.in, args...)

			if got := strings.Contains(stderr, question); got != tt.wantAsked {
				t.Errorf("asked = %v, want %v, stderr: %s", got, tt.wantAsked, stderr)
			}
			if (stub.Unpublished != nil) != tt.wantSent {
				t.Fatalf("request = %v, want sent = %v", stub.Unpublished, tt.wantSent)
			}
			if !tt.wantSent {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Errorf("error = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if r := stub.Unpublished; r.Name != "my-skill" || r.Version != "1.2.0" || r.Reason != "contained a key" {
				t.Errorf("request = %v", r)
			}
			if stdout != "Unpublished my-skill@1.2.0.\n" {
				t.Errorf("stdout = %q", stdout)
			}
			if !strings.Contains(stderr, "Installed copies and database backups still have the content. If it contained a secret, replace the secret.") {
				t.Errorf("stderr = %q", stderr)
			}
		})
	}
}

func unpublishedErr(t *testing.T, version *skillsctlv1.SkillVersion) error {
	t.Helper()
	detail, err := connect.NewErrorDetail(&skillsctlv1.Unpublished{Version: version})
	if err != nil {
		t.Fatal(err)
	}
	connectErr := connect.NewError(connect.CodeNotFound, nil)
	connectErr.AddDetail(detail)
	return connectErr
}

func TestUnpublishMessages(t *testing.T) {
	withReason := unpublishedErr(t, &skillsctlv1.SkillVersion{Version: "1.2.0", UnpublishReason: "contained\n a key"})
	noReason := unpublishedErr(t, &skillsctlv1.SkillVersion{Version: "1.2.0"})
	unpublish := []string{"unpublish", "my-skill@1.2.0", "--yes"}
	tests := []struct {
		name string
		args []string
		err  error
		want string
	}{
		{name: "install", args: []string{"install", "my-skill@1.2.0"}, err: withReason, want: "my-skill@1.2.0 was unpublished: contained a key"},
		{name: "install with a digest", args: []string{"install", "my-skill@1.2.0", "--digest", "sha256:x"}, err: withReason, want: "my-skill@1.2.0 was unpublished: contained a key"},
		{name: "install without a reason", args: []string{"install", "my-skill@1.2.0"}, err: noReason, want: "my-skill@1.2.0 was unpublished"},
		{name: "install when no version is left", args: []string{"install", "my-skill"}, err: unpublishedErr(t, nil), want: "every version of my-skill was unpublished"},
		{name: "unpublish again", args: unpublish, err: withReason, want: "my-skill@1.2.0 was unpublished: contained a key"},
		{name: "missing", args: unpublish, err: connect.NewError(connect.CodeNotFound, nil), want: `version 1.2.0 of skill "my-skill" not found`},
		{name: "not the owner", args: unpublish, err: connect.NewError(connect.CodePermissionDenied, nil), want: "permission denied. Only the owner of this skill or an admin can unpublish it"},
		{name: "not logged in", args: unpublish, err: connect.NewError(connect.CodeUnauthenticated, nil), want: "not authenticated. Run 'skillsctl auth login' and try again"},
		{name: "older registry", args: unpublish, err: connect.NewError(connect.CodeUnimplemented, nil), want: "this registry does not support unpublishing"},
		{name: "empty version", args: []string{"unpublish", "my-skill@", "--yes"}, want: "name a version after the @, or leave out the @ to unpublish every version"},
		{name: "invalid name", args: []string{"unpublish", "My_Skill@1.2.0", "--yes"}, want: "skill name must be lowercase alphanumeric with hyphens, cannot start or end with a hyphen"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stub := &testutil.StubRegistryService{UnpublishErr: tt.err, ContentErr: tt.err}
			ts := testutil.NewStubServerFrom(t, stub)
			args := tt.args
			if args[0] == "install" {
				args = append(args[:len(args):len(args)], "--skills-dir", t.TempDir())
			}
			_, _, err := runWithInput(ts.URL, strings.NewReader(""), args...)
			if err == nil || err.Error() != tt.want {
				t.Errorf("error = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestExploreShowUnpublished(t *testing.T) {
	day := func(d int64) *timestamppb.Timestamp { return &timestamppb.Timestamp{Seconds: 1766448000 + d*86400} }
	tests := []struct {
		name    string
		removed []*skillsctlv1.SkillVersion
		want    string
	}{
		{name: "none", want: ""},
		{name: "with and without a reason", removed: []*skillsctlv1.SkillVersion{
			{Version: "1.10.0", UnpublishedBy: "ann@example.com", UnpublishedAt: day(0), UnpublishReason: "contained a key"},
			{Version: "1.2.0", UnpublishedBy: "bob@example.com", UnpublishedAt: day(1)},
		}, want: "\nUnpublished:\n  1.10.0  2025-12-23 by ann@example.com: contained a key\n  1.2.0   2025-12-24 by bob@example.com\n"},
		{name: "a reason cannot fake another line", removed: []*skillsctlv1.SkillVersion{
			{Version: "1.0.0", UnpublishedBy: "x\n  9.9.9", UnpublishedAt: day(0), UnpublishReason: "a\n\x1b[2Jb"},
		}, want: "\nUnpublished:\n  1.0.0  2025-12-23 by x 9.9.9: a \\x1b[2Jb\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ts := testutil.NewStubServerFrom(t, &testutil.StubRegistryService{Skills: testutil.SeedSkills(), UnpublishedVersions: tt.removed})
			stdout, _, err := runWithInput(ts.URL, strings.NewReader(""), "explore", "show", "data-pipeline")
			if err != nil {
				t.Fatal(err)
			}
			_, got, _ := strings.Cut(stdout, "Source:      internal\n")
			if got != tt.want {
				t.Errorf("got %q\nwant %q", got, tt.want)
			}
		})
	}
}

func TestUnpublishEveryVersion(t *testing.T) {
	const list = "This unpublishes every version of data-pipeline: 1.3.0, 1.2.0\n"
	const question = "Unpublish data-pipeline? This can't be undone. [y/N] "
	left := []*skillsctlv1.SkillVersion{{Version: "1.3.0"}, {Version: "1.2.0"}}
	tests := []struct {
		name       string
		skill      string
		versions   []*skillsctlv1.SkillVersion
		in         string
		yes        bool
		wantStderr string
		wantErr    string
	}{
		{name: "yes", skill: "data-pipeline", versions: left, in: "y\n", wantStderr: list + question},
		{name: "no", skill: "data-pipeline", versions: left, in: "n\n", wantStderr: list + question, wantErr: "nothing was unpublished"},
		{name: "--yes", skill: "data-pipeline", versions: left, yes: true},
		{name: "none left", skill: "data-pipeline", in: "y\n", wantErr: "every version of data-pipeline was unpublished"},
		{name: "missing", skill: "nope", in: "y\n", wantErr: `skill "nope" not found`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stub := &testutil.StubRegistryService{Skills: testutil.SeedSkills(), Versions: tt.versions}
			ts := testutil.NewStubServerFrom(t, stub)
			args := []string{"unpublish", tt.skill}
			if tt.yes {
				args = append(args, "--yes")
			}
			stdout, stderr, err := runWithInput(ts.URL, strings.NewReader(tt.in), args...)
			if !strings.Contains(stderr, tt.wantStderr) {
				t.Errorf("stderr = %q, want %q", stderr, tt.wantStderr)
			}
			if tt.wantErr != "" {
				if err == nil || err.Error() != tt.wantErr {
					t.Errorf("error = %v, want %q", err, tt.wantErr)
				}
				if stub.Unpublished != nil {
					t.Errorf("sent %v", stub.Unpublished)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if r := stub.Unpublished; r.GetName() != tt.skill || r.GetVersion() != "" || !r.GetAllVersions() {
				t.Errorf("request = %v", r)
			}
			if stdout != "Unpublished data-pipeline: 1.3.0, 1.2.0.\n" {
				t.Errorf("stdout = %q", stdout)
			}
		})
	}
}
