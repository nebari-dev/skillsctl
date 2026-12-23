package auth_test

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/go-jose/go-jose/v4"
)

// Tokens are parsed before their signature is checked, so the parser must
// refuse deeply nested headers.
func TestNestedTokenHeaderIsRejected(t *testing.T) {
	const levels = 12000 // fits in the server's header limit
	header := `{"alg":"RS256","x":` + strings.Repeat("[", levels) + strings.Repeat("]", levels) + `}`
	encode := base64.RawURLEncoding.EncodeToString
	token := encode([]byte(header)) + "." + encode([]byte("{}")) + "." + encode([]byte("sig"))
	if _, err := jose.ParseSigned(token, []jose.SignatureAlgorithm{jose.RS256}); err == nil {
		t.Error("a deeply nested header was parsed")
	}
}
