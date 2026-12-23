package registry

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/mod/semver"
)

// semverFullRegexp matches a strict semver string with all three components
// (MAJOR.MINOR.PATCH), optional pre-release, and optional build metadata.
// It accepts an optional leading "v".
var semverFullRegexp = regexp.MustCompile(`^v?\d+\.\d+\.\d+`)

const (
	maxNameLen        = 64
	minNameLen        = 2
	maxDescriptionLen = 2000
	maxTagLen         = 64
	maxTags           = 20
	maxReasonLen      = 500
)

var nameRegexp = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*[a-z0-9]$`)

func validateName(name string) error {
	if len(name) < minNameLen || len(name) > maxNameLen {
		return fmt.Errorf("name must be between %d and %d characters", minNameLen, maxNameLen)
	}
	if !nameRegexp.MatchString(name) {
		return fmt.Errorf("name must be lowercase alphanumeric with hyphens, cannot start or end with a hyphen")
	}
	return nil
}

func validateVersion(version string) error {
	if version == "" {
		return fmt.Errorf("version is required")
	}
	// Require all three components (MAJOR.MINOR.PATCH) before delegating to
	// semver.IsValid, which accepts partial versions like "v1.2".
	if !semverFullRegexp.MatchString(version) {
		return fmt.Errorf("version %q is not valid semver", version)
	}
	v := version
	if v[0] != 'v' {
		v = "v" + v
	}
	if !semver.IsValid(v) {
		return fmt.Errorf("version %q is not valid semver", version)
	}
	return nil
}

var tagRegexp = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*[a-z0-9]$`)

func validateTags(tags []string) error {
	if len(tags) > maxTags {
		return fmt.Errorf("too many tags (max %d)", maxTags)
	}
	for _, tag := range tags {
		if len(tag) > maxTagLen {
			return fmt.Errorf("tag %q exceeds max length of %d", tag, maxTagLen)
		}
		if len(tag) < 2 || !tagRegexp.MatchString(tag) {
			return fmt.Errorf("tag %q must be 2+ lowercase alphanumeric characters with hyphens", tag)
		}
	}
	return nil
}

func validatePublishRequest(name, version, description string, tags []string, content []byte) error {
	if err := validateName(name); err != nil {
		return err
	}
	if err := validateVersion(version); err != nil {
		return err
	}
	if description == "" {
		return fmt.Errorf("description is required")
	}
	if len(description) > maxDescriptionLen {
		return fmt.Errorf("description exceeds max length of %d", maxDescriptionLen)
	}
	if err := validateTags(tags); err != nil {
		return err
	}
	if len(content) == 0 {
		return fmt.Errorf("content is required")
	}
	return nil
}

func validateUnpublishRequest(name, version string, all bool, reason string) error {
	if err := validateName(name); err != nil {
		return err
	}
	switch {
	case all && version != "":
		return errors.New("set either version or all_versions, not both")
	case !all && version == "":
		return errors.New("version is required, or all_versions to unpublish every version")
	case !all:
		if err := validateVersion(version); err != nil {
			return err
		}
	}
	if utf8.RuneCountInString(reason) > maxReasonLen {
		return fmt.Errorf("reason exceeds max length of %d", maxReasonLen)
	}
	if i := strings.IndexFunc(reason, isControl); i >= 0 {
		r, _ := utf8.DecodeRuneInString(reason[i:])
		return fmt.Errorf("reason contains the control character %U", r)
	}
	return nil
}

// isControl reports control characters other than those that lay out text.
func isControl(r rune) bool {
	return unicode.IsControl(r) && !strings.ContainsRune("\n\r\t", r)
}
