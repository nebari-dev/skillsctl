package skillpkg

import (
	"bytes"
	"errors"
	"fmt"

	"go.yaml.in/yaml/v3"
)

// Frontmatter holds the SKILL.md metadata that agents use to select a skill.
// The Agent Skills specification requires both fields:
// https://agentskills.io/specification
type Frontmatter struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
}

// ParseFrontmatter reads the YAML block that opens a SKILL.md file. Other keys
// are ignored. Fields may be empty; use CheckFrontmatter to enforce them.
func ParseFrontmatter(skillMd []byte) (Frontmatter, error) {
	var fm Frontmatter
	text := bytes.TrimPrefix(skillMd, []byte("\xef\xbb\xbf"))
	text = bytes.ReplaceAll(text, []byte("\r\n"), []byte("\n"))

	lines := bytes.Split(text, []byte("\n"))
	if !isDelimiter(lines[0]) {
		return fm, errors.New("SKILL.md must start with YAML frontmatter between '---' lines")
	}
	for i, line := range lines[1:] {
		if !isDelimiter(line) {
			continue
		}
		block := bytes.Join(lines[1:i+1], []byte("\n"))
		if err := yaml.Unmarshal(block, &fm); err != nil {
			return Frontmatter{}, fmt.Errorf("SKILL.md frontmatter is not valid YAML (values containing ': ' must be quoted): %w", err)
		}
		return fm, nil
	}
	return fm, errors.New("SKILL.md frontmatter is not closed with a '---' line")
}

func isDelimiter(line []byte) bool {
	return string(bytes.TrimRight(line, " \t")) == "---"
}

// CheckFrontmatter reports whether content, a skill tarball or a bare SKILL.md,
// has the frontmatter agents need to select the skill once it is installed
// under name. It is a publish-time check: skills published before it existed
// must stay installable, so Validate and Extract do not call it.
func CheckFrontmatter(content []byte, name string) error {
	skillMd := content
	if IsTarball(content) {
		var err error
		if skillMd, err = ReadSkillMd(content); err != nil {
			return err
		}
	}
	fm, err := ParseFrontmatter(skillMd)
	if err != nil {
		return err
	}
	if fm.Name != name {
		return fmt.Errorf("SKILL.md frontmatter name %q must match the published name %q", fm.Name, name)
	}
	if fm.Description == "" {
		return errors.New("SKILL.md frontmatter must have a description")
	}
	return nil
}
