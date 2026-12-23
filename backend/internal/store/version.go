package store

import (
	"golang.org/x/mod/semver"

	skillsctlv1 "github.com/nebari-dev/skillsctl/gen/go/skillsctl/v1"
)

// CompareVersions compares two semantic versions, with or without a leading
// "v". It returns a negative number if a < b, zero if a == b, and a positive
// number if a > b.
func CompareVersions(a, b string) int {
	if a != "" && a[0] != 'v' {
		a = "v" + a
	}
	if b != "" && b[0] != 'v' {
		b = "v" + b
	}
	return semver.Compare(a, b)
}

// LatestVersion returns the highest version that is not unpublished, or "".
func LatestVersion(versions []*skillsctlv1.SkillVersion) string {
	latest := ""
	for _, v := range versions {
		if v.UnpublishedAt == nil && (latest == "" || CompareVersions(v.Version, latest) > 0) {
			latest = v.Version
		}
	}
	return latest
}
