package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// revokeTimeout is short, because the user waits for it when they log out.
const revokeTimeout = 10 * time.Second

// Revoke asks the provider to revoke the refresh token (RFC 7009), so that a
// copy of it stops working. It does nothing if there is no refresh token.
func Revoke(ctx context.Context, tok *CachedToken) error {
	if tok == nil || tok.RefreshToken == "" {
		return nil
	}
	if tok.RevocationEndpoint == "" {
		return errors.New("the login has no revocation endpoint. Either the provider has none, or the login is from an older version of skillsctl")
	}
	endpoint, err := url.Parse(tok.RevocationEndpoint)
	if err != nil {
		return fmt.Errorf("invalid revocation endpoint: %w", err)
	}
	if err := requireSecure(endpoint); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(ctx, revokeTimeout)
	defer cancel()
	form := url.Values{
		"token":           {tok.RefreshToken},
		"token_type_hint": {"refresh_token"},
		"client_id":       {tok.ClientID},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tok.RevocationEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	// After most redirects, Go gets the new page without sending the token.
	if resp.Request.Method != http.MethodPost {
		return errors.New("the revocation endpoint redirected to another page")
	}
	// Providers also answer 200 for a token that is no longer valid.
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status %d from revocation endpoint", resp.StatusCode)
	}
	return nil
}
