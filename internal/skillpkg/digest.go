package skillpkg

import (
	"crypto/sha256"
	"fmt"
)

// Digest returns the content digest of a skill package in the "sha256:<hex>"
// form recorded by the registry and accepted by install --digest.
func Digest(content []byte) string {
	return fmt.Sprintf("sha256:%x", sha256.Sum256(content))
}
