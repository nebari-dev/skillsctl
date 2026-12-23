package cmd

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/nebari-dev/skillsctl/cli/internal/auth"
)

var credentialsPath string

func addAuthCmd(root *cobra.Command) {
	authCmd := &cobra.Command{
		Use:   "auth",
		Short: "Manage authentication with the registry",
	}

	loginCmd := &cobra.Command{
		Use:   "login",
		Short: "Authenticate with the registry via OIDC device flow",
		Long: `Start an OIDC device authorization flow against the registry's configured
identity provider. The CLI prints a URL and a user code; open the URL in any
browser, enter the code, and approve. The resulting tokens are cached at
~/.config/skillsctl/credentials.json (or the path passed to --credentials-path)
and refreshed automatically on subsequent commands.

If the server is running without OIDC configured, this command prints a notice
and exits successfully without writing credentials.`,
		Example: `  skillsctl auth login`,
		RunE:    runAuthLogin,
	}

	statusCmd := &cobra.Command{
		Use:     "status",
		Short:   "Show the active identity and token expiry",
		Example: `  skillsctl auth status`,
		RunE:    runAuthStatus,
	}

	logoutCmd := &cobra.Command{
		Use:   "logout",
		Short: "Log out and revoke the refresh token",
		Long: `Delete the cached credentials, and ask the identity provider to revoke the
refresh token so that a copy of it stops working.

If the provider can't be reached or doesn't support this, you are still logged
out on this machine and the command prints a warning.`,
		Example: `  skillsctl auth logout`,
		RunE:    runAuthLogout,
	}

	authCmd.AddCommand(loginCmd, statusCmd, logoutCmd)
	root.AddCommand(authCmd)
}

func resolveCredentialsPath() string {
	if credentialsPath != "" {
		return credentialsPath
	}
	return auth.DefaultCredentialsPath()
}

func runAuthLogin(cmd *cobra.Command, _ []string) error {
	serverURL := getAPIURL()
	fmt.Fprintf(cmd.ErrOrStderr(), "Fetching auth config from %s...\n", serverURL)

	pending, err := auth.StartDeviceFlow(cmd.Context(), serverURL)
	if err != nil {
		if errors.Is(err, auth.ErrAuthDisabled) {
			fmt.Fprintln(cmd.OutOrStdout(), "Server does not require authentication.")
			return nil
		}
		return err
	}

	// HTTPS warning
	if !strings.HasPrefix(pending.VerificationURI, "https://") &&
		!strings.HasPrefix(pending.VerificationURI, "http://localhost") &&
		!strings.HasPrefix(pending.VerificationURI, "http://127.0.0.1") {
		fmt.Fprintf(cmd.ErrOrStderr(), "Warning: OIDC issuer is not using HTTPS.\n")
	}

	// Display verification info
	if pending.VerificationURIComplete != "" {
		fmt.Fprintf(cmd.ErrOrStderr(), "\nGo to: %s\n", pending.VerificationURIComplete)
	} else {
		fmt.Fprintf(cmd.ErrOrStderr(), "\nGo to: %s\nEnter code: %s\n", pending.VerificationURI, pending.UserCode)
	}
	fmt.Fprintf(cmd.ErrOrStderr(), "\nWaiting for authentication...\n")

	// Poll for token
	result, err := auth.PollForToken(cmd.Context(), pending, 0)
	if err != nil {
		return err
	}

	// Save credentials
	registry, err := auth.Origin(serverURL)
	if err != nil {
		return err
	}
	path := resolveCredentialsPath()
	tok := &auth.CachedToken{
		IDToken:            result.IDToken,
		Expiry:             result.Expiry,
		RefreshToken:       result.RefreshToken,
		RefreshExpiry:      result.RefreshExpiry,
		TokenEndpoint:      result.TokenEndpoint,
		ClientID:           result.ClientID,
		RevocationEndpoint: result.RevocationEndpoint,
		Registry:           registry,
	}
	if err := auth.SaveToken(path, tok); err != nil {
		return fmt.Errorf("save credentials: %w", err)
	}

	fmt.Fprintf(cmd.OutOrStdout(), "Logged in as %s\n", result.Email)
	return nil
}

func runAuthStatus(cmd *cobra.Command, _ []string) error {
	path := resolveCredentialsPath()

	// Use LoadTokenRaw to distinguish expired from missing
	tok, _ := auth.LoadTokenRaw(path)
	if tok == nil {
		return fmt.Errorf("not logged in")
	}

	if time.Now().After(tok.Expiry) {
		return fmt.Errorf("session expired. Run 'skillsctl auth login' to re-authenticate")
	}

	email, _ := auth.DecodeJWTClaims(tok.IDToken)
	fmt.Fprintf(cmd.OutOrStdout(), "Logged in as %s\n", email)
	fmt.Fprintf(cmd.OutOrStdout(), "Token expires at %s\n", tok.Expiry.UTC().Format("2006-01-02 15:04:05 UTC"))
	if tok.Registry == "" {
		fmt.Fprintln(cmd.OutOrStdout(), "This login does not record which registry it is for, so it is no longer used. Run 'skillsctl auth login' to log in again.")
	} else {
		fmt.Fprintf(cmd.OutOrStdout(), "Registry: %s\n", tok.Registry)
	}
	return nil
}

func runAuthLogout(cmd *cobra.Command, _ []string) error {
	path := resolveCredentialsPath()
	tok, _ := auth.LoadTokenRaw(path)
	_, statErr := os.Stat(path)
	deleteErr := auth.DeleteToken(path) // first, in case the user interrupts the request
	err := auth.Revoke(cmd.Context(), tok)
	if tok == nil && statErr == nil {
		err = errors.New("could not read the saved login")
	}
	if err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "Warning: the refresh token may not be revoked: %s. A copy of it could keep working until it expires.\n", oneLine(err.Error()))
	}
	if deleteErr != nil {
		return fmt.Errorf("delete the saved login: %w", deleteErr)
	}
	fmt.Fprintln(cmd.OutOrStdout(), "Logged out")
	return nil
}
