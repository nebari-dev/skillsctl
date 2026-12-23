package cmd

import (
	"bytes"
	"testing"

	"github.com/nebari-dev/skillsctl/internal/skillpkg"
)

// File names come from the skill directory, which someone else may have written.
func TestReportFilesQuotesControlCharacters(t *testing.T) {
	tests := []struct {
		name, file, want string
	}{
		{name: "plain", file: "docs/r\u00e9sum\u00e9 1.md", want: "docs/r\u00e9sum\u00e9 1.md"},
		{name: "escape sequence", file: "a\x1b[2K", want: `"a\x1b[2K"`},
		{name: "newline", file: "a\n  b", want: `"a\n  b"`},
		{name: "blank character", file: "a\u2800b", want: `"a\u2800b"`},
		{name: "directory", file: ".git/", want: ".git/"},
		{name: "text direction override", file: "a\u202eb", want: `"a\u202eb"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			reportFiles(&out, &skillpkg.Package{Files: []string{tt.file}, Skipped: []string{tt.file}})
			want := "Packaging 1 file(s):\n  " + tt.want + "\nSkipping hidden files (use --include-hidden to publish them):\n  " + tt.want + "\n"
			if out.String() != want {
				t.Errorf("got %q, want %q", out.String(), want)
			}
		})
	}
}
