package cmd_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/nebari-dev/skillsctl/cli/cmd"
	"github.com/nebari-dev/skillsctl/cli/internal/testutil"
	skillsctlv1 "github.com/nebari-dev/skillsctl/gen/go/skillsctl/v1"
)

func TestExploreOutput(t *testing.T) {
	ts := testutil.NewStubServerFrom(t, &testutil.StubRegistryService{
		Skills: testutil.SeedSkills(),
		Versions: []*skillsctlv1.SkillVersion{
			{Version: "1.10.0", Digest: "sha256:aaa"},
			{Version: "1.9.0", Digest: "sha256:bbb"},
			{Version: "0.1.0"}, // published before digests were recorded
		},
	})
	tests := []struct {
		name string
		args []string
		want []string
	}{
		{name: "list", args: []string{"explore"}, want: []string{
			"SOURCE    NAME           OWNER     TAGS            VERSION\n",
			"internal  data-pipeline  data-eng  data,spark      1.3.0\n",
		}},
		{name: "show", args: []string{"explore", "show", "data-pipeline"}, want: []string{
			"  1.10.0  sha256:aaa\n  1.9.0   sha256:bbb\n  0.1.0\n",
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			root := cmd.NewRootCmd()
			root.SetOut(&out)
			root.SetArgs(append(tt.args, "--api-url", ts.URL))
			if err := root.Execute(); err != nil {
				t.Fatal(err)
			}
			for _, want := range tt.want {
				if !strings.Contains(out.String(), want) {
					t.Errorf("want %q in:\n%s", want, out.String())
				}
			}
			// The server does not count installs, so showing 0 would mislead.
			if strings.Contains(strings.ToLower(out.String()), "installs") {
				t.Errorf("output shows an install count:\n%s", out.String())
			}
		})
	}
}

func TestExploreCommand(t *testing.T) {
	ts := testutil.NewStubServer(t, testutil.SeedSkills())

	var buf bytes.Buffer
	root := cmd.NewRootCmd()
	root.SetOut(&buf)
	root.SetArgs([]string{"explore", "--api-url", ts.URL})

	if err := root.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	output := buf.String()
	if !strings.Contains(output, "data-pipeline") {
		t.Errorf("expected output to contain 'data-pipeline', got:\n%s", output)
	}
	if !strings.Contains(output, "code-review") {
		t.Errorf("expected output to contain 'code-review', got:\n%s", output)
	}
	if !strings.Contains(output, "SOURCE") {
		t.Errorf("expected table header, got:\n%s", output)
	}
}

func TestExploreShow_VerboseRejectsAlteredContent(t *testing.T) {
	ts := testutil.NewStubServerFrom(t, &testutil.StubRegistryService{
		Skills:   testutil.SeedSkills(),
		Content:  map[string][]byte{"data-pipeline": []byte("published")},
		Tampered: map[string][]byte{"data-pipeline": []byte("altered-bytes")},
	})

	var out, errOut bytes.Buffer
	root := cmd.NewRootCmd()
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetArgs([]string{"explore", "show", "data-pipeline", "--verbose", "--api-url", ts.URL})
	if err := root.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if strings.Contains(out.String(), "altered-bytes") {
		t.Errorf("unverified content was displayed:\n%s", out.String())
	}
	if !strings.Contains(errOut.String(), "digest mismatch") {
		t.Errorf("expected a digest mismatch warning, got:\n%s", errOut.String())
	}
}

func TestExploreShowCommand(t *testing.T) {
	ts := testutil.NewStubServer(t, testutil.SeedSkills())

	var buf bytes.Buffer
	root := cmd.NewRootCmd()
	root.SetOut(&buf)
	root.SetArgs([]string{"explore", "show", "data-pipeline", "--api-url", ts.URL})

	if err := root.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	output := buf.String()
	if !strings.Contains(output, "data-pipeline") {
		t.Errorf("expected 'data-pipeline' in output, got:\n%s", output)
	}
	if !strings.Contains(output, "Description:") {
		t.Errorf("expected 'Description:' in output, got:\n%s", output)
	}
}

func TestExploreShowVerbose(t *testing.T) {
	content := map[string][]byte{
		"data-pipeline": []byte("# Data Pipeline\nHelps with data pipelines"),
	}
	ts := testutil.NewStubServerWithContent(t, testutil.SeedSkills(), content)

	var buf bytes.Buffer
	root := cmd.NewRootCmd()
	root.SetOut(&buf)
	root.SetArgs([]string{"explore", "show", "data-pipeline", "--verbose", "--api-url", ts.URL})

	if err := root.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	output := buf.String()
	if !strings.Contains(output, "--- Content ---") {
		t.Errorf("expected content section header, got:\n%s", output)
	}
	if !strings.Contains(output, "Helps with data pipelines") {
		t.Errorf("expected skill content, got:\n%s", output)
	}
}

func TestExploreShowVerboseNoContent(t *testing.T) {
	// No content map - stub returns CodeNotFound
	ts := testutil.NewStubServer(t, testutil.SeedSkills())

	var buf bytes.Buffer
	var errBuf bytes.Buffer
	root := cmd.NewRootCmd()
	root.SetOut(&buf)
	root.SetErr(&errBuf)
	root.SetArgs([]string{"explore", "show", "data-pipeline", "--verbose", "--api-url", ts.URL})

	if err := root.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Should still show metadata
	if !strings.Contains(buf.String(), "data-pipeline") {
		t.Errorf("expected skill metadata, got:\n%s", buf.String())
	}
	// Warning should appear on stderr
	if !strings.Contains(errBuf.String(), "Warning") {
		t.Errorf("expected warning on stderr, got:\n%s", errBuf.String())
	}
}
