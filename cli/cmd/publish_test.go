package cmd_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"

	"github.com/nebari-dev/skillsctl/cli/cmd"
	"github.com/nebari-dev/skillsctl/cli/internal/testutil"
)

func writeSkillDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("# My Skill\nDoes stuff\n"), 0o644); err != nil {
		t.Fatalf("write SKILL.md: %v", err)
	}
	return dir
}

func TestPublish(t *testing.T) {
	ts := testutil.NewStubServer(t, nil)
	dir := writeSkillDir(t)

	var buf bytes.Buffer
	root := cmd.NewRootCmd()
	root.SetOut(&buf)
	root.SetArgs([]string{
		"publish",
		"--name", "my-skill",
		"--version", "1.0.0",
		"--description", "A test skill",
		"--dir", dir,
		"--tag", "go",
		"--tag", "testing",
		"--api-url", ts.URL,
	})

	if err := root.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	output := buf.String()
	if !strings.Contains(output, "Published my-skill@1.0.0") {
		t.Errorf("expected success message, got:\n%s", output)
	}
	if !strings.Contains(output, "sha256:") {
		t.Errorf("expected digest in output, got:\n%s", output)
	}
}

func TestPublish_DirNotFound(t *testing.T) {
	ts := testutil.NewStubServer(t, nil)

	root := cmd.NewRootCmd()
	root.SetArgs([]string{
		"publish",
		"--name", "my-skill",
		"--version", "1.0.0",
		"--description", "desc",
		"--dir", "/nonexistent/dir",
		"--api-url", ts.URL,
	})

	err := root.Execute()
	if err == nil {
		t.Fatal("expected error for missing directory")
	}
}

func TestPublish_MissingSkillMd(t *testing.T) {
	ts := testutil.NewStubServer(t, nil)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "other.md"), []byte("nope"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	root := cmd.NewRootCmd()
	root.SetArgs([]string{
		"publish",
		"--name", "my-skill",
		"--version", "1.0.0",
		"--description", "desc",
		"--dir", dir,
		"--api-url", ts.URL,
	})

	err := root.Execute()
	if err == nil {
		t.Fatal("expected error for missing SKILL.md")
	}
	if !strings.Contains(err.Error(), "SKILL.md") {
		t.Errorf("expected error mentioning SKILL.md, got: %v", err)
	}
}

func TestPublish_AlreadyExists(t *testing.T) {
	ts := testutil.NewStubServerFull(t, nil, nil,
		connect.NewError(connect.CodeAlreadyExists, nil))
	dir := writeSkillDir(t)

	var buf bytes.Buffer
	root := cmd.NewRootCmd()
	root.SetOut(&buf)
	root.SetErr(&buf)
	root.SetArgs([]string{
		"publish",
		"--name", "my-skill",
		"--version", "1.0.0",
		"--description", "desc",
		"--dir", dir,
		"--api-url", ts.URL,
	})

	err := root.Execute()
	if err == nil {
		t.Fatal("expected error for already exists")
	}
	if !strings.Contains(err.Error(), "already exists") {
		t.Errorf("expected 'already exists' message, got: %v", err)
	}
}

func TestPublish_MetadataFromFrontmatter(t *testing.T) {
	const valid = "---\nname: my-skill\ndescription: From frontmatter.\n---\n# My Skill\n"

	tests := []struct {
		name            string
		skillMd         string
		args            []string
		wantName        string
		wantDescription string
		wantWarning     string
		wantErr         string
	}{
		{name: "both default from frontmatter", skillMd: valid, wantName: "my-skill", wantDescription: "From frontmatter."},
		{name: "description flag overrides with a warning", skillMd: valid, args: []string{"--description", "From flag."}, wantName: "my-skill", wantDescription: "From flag.", wantWarning: "--description differs"},
		{name: "matching description flag does not warn", skillMd: valid, args: []string{"--description", "From frontmatter."}, wantName: "my-skill", wantDescription: "From frontmatter."},
		{name: "name flag is sent as given", skillMd: valid, args: []string{"--name", "other"}, wantName: "other", wantDescription: "From frontmatter.", wantWarning: "--name \"other\" differs"},
		{name: "flags without frontmatter leave validation to the server", skillMd: "# My Skill\n", args: []string{"--name", "my-skill", "--description", "d"}, wantName: "my-skill", wantDescription: "d"},
		{name: "no frontmatter and no flags", skillMd: "# My Skill\n", wantErr: "must start with YAML frontmatter"},
		{name: "frontmatter without name", skillMd: "---\ndescription: d\n---\n", wantErr: "skill has no name"},
		{name: "frontmatter without description", skillMd: "---\nname: my-skill\n---\n", wantErr: "skill has no description"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stub := &testutil.StubRegistryService{}
			ts := testutil.NewStubServerFrom(t, stub)
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(tt.skillMd), 0o644); err != nil {
				t.Fatal(err)
			}

			var errOut bytes.Buffer
			root := cmd.NewRootCmd()
			root.SetErr(&errOut)
			root.SetArgs(append([]string{"publish", "--version", "1.0.0", "--dir", dir, "--api-url", ts.URL, "--credentials-path", filepath.Join(t.TempDir(), "credentials.json")}, tt.args...))
			err := root.Execute()

			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("got error %v, want one containing %q", err, tt.wantErr)
				}
				if stub.Published != nil {
					t.Error("publish request was sent despite the error")
				}
				return
			}
			if err != nil {
				t.Fatalf("publish: %v", err)
			}
			if stub.Published.Name != tt.wantName || stub.Published.Description != tt.wantDescription {
				t.Errorf("published %q / %q, want %q / %q", stub.Published.Name, stub.Published.Description, tt.wantName, tt.wantDescription)
			}
			if tt.wantWarning == "" && strings.Contains(errOut.String(), "Warning") {
				t.Errorf("unexpected warning: %s", errOut.String())
			}
			if !strings.Contains(errOut.String(), tt.wantWarning) {
				t.Errorf("want warning containing %q, got: %s", tt.wantWarning, errOut.String())
			}

		})
	}
}
