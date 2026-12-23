package auth_test

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/nebari-dev/skillsctl/backend/internal/auth"
)

// The verifier parses the header before it checks the signature, so these must
// be refused without reaching it.
func TestValidator_RefusesTokenHeadersBeforeParsing(t *testing.T) {
	fake := newFakeOIDC(t)
	v, err := auth.NewValidator(context.Background(), auth.Config{IssuerURL: fake.server.URL, ClientID: "skillsctl-cli"})
	if err != nil {
		t.Fatal(err)
	}
	encode := base64.RawURLEncoding.EncodeToString
	header := func(filler string) string { return encode([]byte(`{"alg":"RS256","x":` + filler + `}`)) }
	rest := "." + encode([]byte("{}")) + "." + encode([]byte("sig"))

	tests := []struct {
		name        string
		token       string
		wantRefused bool
	}{
		{"ordinary header", header(`"y"`) + rest, false}, // fails later, on the signature
		{"long key ID and certificate hashes", header(`"`+strings.Repeat("y", 600)+`"`) + rest, false},
		{"just over the limit", strings.Repeat("A", 1025) + rest, true},
		{"nested arrays", header(strings.Repeat("[", 9000)+strings.Repeat("]", 9000)) + rest, true},
		{"many objects", header("["+strings.Repeat("{},", 5000)+"{}]") + rest, true},
		{"JSON serialization", `{"payload":"e30","protected":"` + header(`"y"`) + `","signature":"c2ln"}`, true},
		{"JSON serialization after a space", ` {"payload":"e30","x":"a.b.c"}`, true},
		{"no segments", "token", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := v.Validate(context.Background(), tt.token)
			if err == nil {
				t.Fatal("token was accepted")
			}
			if refused := strings.Contains(err.Error(), "token header is missing or too large"); refused != tt.wantRefused {
				t.Errorf("refused before parsing = %v, want %v (error: %v)", refused, tt.wantRefused, err)
			}
		})
	}
}
