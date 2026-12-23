package cmd

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/nebari-dev/skillsctl/cli/internal/api"
	"github.com/nebari-dev/skillsctl/cli/internal/auth"
)

var (
	apiURL  string
	version = "dev"
)

func NewRootCmd() *cobra.Command {
	rootCmd := &cobra.Command{
		Use:   "skillsctl",
		Short: "Discover, install, and publish Claude Code skills",
		Long: `skillsctl is the CLI for the SkillsCtl skill registry. Use it to browse
and install skills published by your team or organization, and to publish
your own. Skills install into ~/.claude/skills/ by default and are picked
up automatically by Claude Code at session start.`,
	}
	rootCmd.Version = version

	rootCmd.PersistentFlags().StringVar(&apiURL, "api-url", "", "Registry URL; overrides the api_url setting from config and SKILLCTL_API_URL")
	rootCmd.PersistentFlags().StringVar(&credentialsPath, "credentials-path", "", "Credentials file path (for testing)")

	cobra.OnInitialize(func() {
		home, _ := os.UserHomeDir()
		viper.SetDefault("api_url", "http://localhost:8080")
		viper.SetDefault("skills_dir", filepath.Join(home, ".claude", "skills"))
		viper.SetConfigName("config")
		viper.SetConfigType("yaml")
		viper.AddConfigPath(home + "/.config/skillsctl")
		viper.SetEnvPrefix("SKILLCTL")
		viper.AutomaticEnv()
		_ = viper.ReadInConfig()
	})

	addExploreCmd(rootCmd)
	addConfigCmd(rootCmd)
	addPublishCmd(rootCmd)
	addUnpublishCmd(rootCmd)
	addInstallCmd(rootCmd)
	addAuthCmd(rootCmd)
	return rootCmd
}

func getAPIURL() string {
	if apiURL != "" {
		return apiURL
	}
	return viper.GetString("api_url")
}

// getClientCtx builds an API client using cached credentials, attempting a
// silent refresh_token grant if the cached ID token is near expiry. Credentials
// for another registry are left alone and the client is unauthenticated.
func getClientCtx(ctx context.Context, warn io.Writer) *api.Client {
	path := resolveCredentialsPath()
	saved, _ := auth.LoadTokenRaw(path)
	origin, err := auth.Origin(getAPIURL())
	if saved == nil || err != nil {
		return api.NewClient(getAPIURL()) // an invalid URL fails when it is used
	}
	if saved.Registry != origin {
		fmt.Fprintf(warn, "Warning: %s If %s is your registry and needs a login, run 'skillsctl auth login'.\n", describeSavedLogin(saved), origin)
		return api.NewClient(getAPIURL())
	}

	token := ""
	if tok, _ := auth.RefreshIfNeeded(ctx, path, saved); tok != nil {
		token = tok.IDToken
	}
	return api.NewClient(getAPIURL(), api.WithToken(token))
}

func describeSavedLogin(tok *auth.CachedToken) string {
	if tok.Registry == "" {
		return "not using your saved login, because it does not record which registry it is for."
	}
	return fmt.Sprintf("not using your saved login, because it is for %s.", tok.Registry)
}

func Execute() {
	if err := execute(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		os.Exit(1)
	}
}

func execute(args []string, stdout, stderr io.Writer) error {
	root := NewRootCmd()
	root.SetArgs(args)
	root.SetOut(safeWriter{stdout})
	root.SetErr(safeWriter{stderr})
	return root.Execute()
}
