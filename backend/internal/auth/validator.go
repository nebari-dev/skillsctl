package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
)

// TokenValidator validates a raw Bearer token and returns the extracted claims.
// The interceptor depends on this interface for testability.
type TokenValidator interface {
	Validate(ctx context.Context, rawToken string) (*Claims, error)
}

// Validator is the production OIDC token validator.
// It fetches JWKS from the OIDC provider and verifies JWT signatures.
type Validator struct {
	verifier *oidc.IDTokenVerifier
	cfg      Config
}

var _ TokenValidator = (*Validator)(nil)

// providerTimeout limits each request to the OIDC provider.
var providerTimeout = 10 * time.Second // shortened in tests

// NewValidator creates a Validator by fetching the OIDC discovery document
// from cfg.IssuerURL. Fails fast if the provider is unreachable.
func NewValidator(ctx context.Context, cfg Config) (*Validator, error) {
	// The provider keeps this client to fetch signing keys. Without a timeout, a
	// provider that stops answering holds every request with an unknown key.
	ctx = oidc.ClientContext(ctx, &http.Client{Timeout: providerTimeout})
	provider, err := oidc.NewProvider(ctx, cfg.IssuerURL)
	if err != nil {
		return nil, fmt.Errorf("oidc discovery %s: %w", cfg.IssuerURL, err)
	}
	verifier := provider.Verifier(&oidc.Config{
		ClientID: cfg.ClientID,
	})
	return &Validator{verifier: verifier, cfg: cfg}, nil
}

// maxTokenHeaderBytes limits the encoded JWT header. Real ones are a few
// hundred bytes: an algorithm, a key ID, and sometimes a certificate hash.
const maxTokenHeaderBytes = 1 << 10

// checkTokenHeader runs before the token is parsed. The verifier decodes the
// header JSON before it checks the signature, and hostile JSON takes up to a
// hundred times its size in memory. The JSON form of a JWS, which starts with
// a brace, is refused because its header is not in the first segment.
func checkTokenHeader(rawToken string) error {
	header, _, ok := strings.Cut(rawToken, ".")
	if !ok || len(header) > maxTokenHeaderBytes || strings.Contains(header, "{") {
		return errors.New("token header is missing or too large")
	}
	return nil
}

// Validate verifies the token signature, expiry, and audience, then extracts claims.
func (v *Validator) Validate(ctx context.Context, rawToken string) (*Claims, error) {
	if err := checkTokenHeader(rawToken); err != nil {
		return nil, err
	}

	idToken, err := v.verifier.Verify(ctx, rawToken)
	if err != nil {
		return nil, fmt.Errorf("verify token: %w", err)
	}

	// Claims() unmarshals the already-verified JWT payload into a map.
	// This can only fail if the OIDC library has an internal JSON bug
	// after successful verification - effectively unreachable in practice.
	var raw map[string]any
	if err := idToken.Claims(&raw); err != nil {
		return nil, fmt.Errorf("extract claims: %w", err)
	}

	claims := &Claims{
		Subject: idToken.Subject,
	}

	// Without email_verified, the user may have entered someone else's address.
	// Some providers send the claim as a string.
	if verified := raw["email_verified"]; verified == true || verified == "true" {
		claims.Email, _ = raw["email"].(string)
	}

	if groups, ok := raw[v.cfg.GroupsClaim]; ok {
		if arr, ok := groups.([]any); ok {
			for _, g := range arr {
				if s, ok := g.(string); ok {
					claims.Groups = append(claims.Groups, s)
				}
			}
		}
	}

	return claims, nil
}

// IsAdmin checks whether the claims include the given admin group. Nobody is an
// admin if the group is empty.
// This is a pure function with no dependency on the OIDC provider.
func IsAdmin(adminGroup string, claims *Claims) bool {
	if claims == nil || adminGroup == "" {
		return false
	}
	for _, g := range claims.Groups {
		if g == adminGroup {
			return true
		}
	}
	return false
}
