package store

import "golang.org/x/mod/semver"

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
