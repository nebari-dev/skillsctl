package skillpkg

import (
	"strings"
	"testing"
)

func TestCheckFrontmatter(t *testing.T) {
	tests := []struct {
		name    string
		skillMd string
		wantErr string
	}{
		{name: "valid", skillMd: "---\nname: demo\ndescription: Use when demoing.\n---\n# Demo\n"},
		{name: "other keys are ignored", skillMd: "---\nname: demo\ndescription: d\nmetadata:\n  a: b\nallowed-tools: Read\n---\n"},
		{name: "folded description", skillMd: "---\nname: demo\ndescription: >\n  Use when\n  demoing.\n---\nbody"},
		{name: "windows line endings", skillMd: "---\r\nname: demo\r\ndescription: d\r\n---\r\n# Demo\r\n"},
		{name: "byte order mark", skillMd: "\ufeff---\nname: demo\ndescription: d\n---\n"},
		{name: "horizontal rule in body", skillMd: "---\nname: demo\ndescription: d\n---\ntext\n\n---\n\nmore: [text\n"},
		{name: "longest allowed description", skillMd: "---\nname: demo\ndescription: " + strings.Repeat("é", 1024) + "\n---\n"},
		// Decoding these into a struct takes hundreds of megabytes.
		{name: "many repeated keys", skillMd: "---\nname: demo\ndescription: d\n" + strings.Repeat("a: 1\n", 1000) + "---\n"},
		{name: "oversized block", skillMd: "---\nname: demo\ndescription: d\n" + strings.Repeat("# x\n", 20000) + "---\n", wantErr: "larger than"},
		{name: "description too long", skillMd: "---\nname: demo\ndescription: " + strings.Repeat("x", 1025) + "\n---\n", wantErr: "1025 characters"},
		{name: "blank description", skillMd: "---\nname: demo\ndescription: '  '\n---\n", wantErr: "must have a description"},
		{name: "null description", skillMd: "---\nname: demo\ndescription: ~\n---\n", wantErr: "must have a description"},
		{name: "list description", skillMd: "---\nname: demo\ndescription: [a, b]\n---\n", wantErr: "description must be text"},
		{name: "duplicate name", skillMd: "---\nname: demo\nname: other\ndescription: d\n---\n", wantErr: "name more than once"},
		{name: "not a mapping", skillMd: "---\n- a\n---\n", wantErr: "'key: value'"},
		{name: "no frontmatter", skillMd: "# Demo\n", wantErr: "must start with YAML frontmatter"},
		{name: "empty file", skillMd: "", wantErr: "must start with YAML frontmatter"},
		{name: "frontmatter after heading", skillMd: "# Demo\n---\nname: demo\ndescription: d\n---\n", wantErr: "must start with YAML frontmatter"},
		{name: "unclosed", skillMd: "---\nname: demo\ndescription: d\n", wantErr: "not closed"},
		{name: "invalid yaml", skillMd: "---\nname: demo\ndescription: Use when: demoing\n---\n", wantErr: "not valid YAML"},
		{name: "empty block", skillMd: "---\n---\n# Demo\n", wantErr: "must match the published name"},
		{name: "missing name", skillMd: "---\ndescription: d\n---\n", wantErr: "must match the published name"},
		{name: "different name", skillMd: "---\nname: other\ndescription: d\n---\n", wantErr: `"other" must match the published name "demo"`},
		{name: "missing description", skillMd: "---\nname: demo\n---\n", wantErr: "must have a description"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, dir, "SKILL.md", []byte(tt.skillMd))
			writeFile(t, dir, "A.md", []byte("sorts before SKILL.md"))
			tarball, err := Pack(dir)
			if err != nil {
				t.Fatalf("Pack: %v", err)
			}

			for form, content := range map[string][]byte{"bare": []byte(tt.skillMd), "tarball": tarball} {
				err := CheckFrontmatter(content, "demo")
				if tt.wantErr == "" {
					if err != nil {
						t.Errorf("%s: unexpected error: %v", form, err)
					}
					continue
				}
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Errorf("%s: got error %v, want one containing %q", form, err, tt.wantErr)
				}
			}
		})
	}
}
