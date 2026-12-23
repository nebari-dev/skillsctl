package skillpkg

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

// Frontmatter holds the SKILL.md metadata that agents use to select a skill.
// The Agent Skills specification requires both fields:
// https://agentskills.io/specification
type Frontmatter struct {
	Name        string
	Description string
}

const (
	// maxFrontmatterBytes bounds the YAML parsed from untrusted uploads. Real
	// frontmatter is a few hundred bytes.
	maxFrontmatterBytes = 64 << 10
	// maxDescriptionChars is the limit in the Agent Skills specification.
	maxDescriptionChars = 1024
)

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
		return decodeFrontmatter(bytes.Join(lines[1:i+1], []byte("\n")))
	}
	return fm, errors.New("SKILL.md frontmatter is not closed with a '---' line")
}

// decodeFrontmatter reads the fields from the YAML node tree instead of
// unmarshalling into Frontmatter. Decoding into a struct or map compares every
// pair of keys and builds an error for each duplicate, which lets a few
// kilobytes of repeated keys use gigabytes of memory.
func decodeFrontmatter(block []byte) (Frontmatter, error) {
	var fm Frontmatter
	if len(block) > maxFrontmatterBytes {
		return fm, fmt.Errorf("SKILL.md frontmatter is larger than %d bytes", maxFrontmatterBytes)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(block, &doc); err != nil {
		return fm, fmt.Errorf("SKILL.md frontmatter is not valid YAML (values containing ': ' must be quoted): %w", err)
	}
	if len(doc.Content) == 0 {
		return fm, nil // empty block
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return fm, errors.New("SKILL.md frontmatter must be a list of 'key: value' fields")
	}

	seen := map[string]bool{}
	for i := 0; i+1 < len(root.Content); i += 2 {
		key, value := root.Content[i].Value, root.Content[i+1]
		var field *string
		switch key {
		case "name":
			field = &fm.Name
		case "description":
			field = &fm.Description
		default:
			continue
		}
		if seen[key] {
			return Frontmatter{}, fmt.Errorf("SKILL.md frontmatter sets %s more than once", key)
		}
		seen[key] = true
		if value.Kind != yaml.ScalarNode {
			return Frontmatter{}, fmt.Errorf("SKILL.md frontmatter %s must be text", key)
		}
		if value.Tag != "!!null" {
			*field = strings.TrimSpace(value.Value)
		}
	}
	return fm, nil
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
	if n := utf8.RuneCountInString(fm.Description); n > maxDescriptionChars {
		return fmt.Errorf("SKILL.md frontmatter description is %d characters, the limit is %d", n, maxDescriptionChars)
	}
	return nil
}
