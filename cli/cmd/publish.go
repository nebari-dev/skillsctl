package cmd

import (
	"errors"
	"fmt"
	"io"
	"strconv"

	"connectrpc.com/connect"
	"github.com/spf13/cobra"

	"github.com/nebari-dev/skillsctl/internal/skillpkg"
)

func addPublishCmd(root *cobra.Command) {
	var (
		name        string
		version     string
		description string
		dirPath     string
		tags        []string
		changelog   string

		includeHidden bool
	)

	publishCmd := &cobra.Command{
		Use:   "publish",
		Short: "Publish a skill to the registry",
		Long: `Package a skill directory and upload it to the registry.

The directory passed via --dir must contain SKILL.md at its root, opening
with YAML frontmatter that sets the skill's name and description.
Subdirectories (scripts/, references/, assets/) are packaged and
preserved on install. Files and directories whose name starts with a dot
are left out unless you pass --include-hidden. Versions are immutable once published, so each
publish must use a new --version.`,
		Example: `  # Publish the first version of a skill
  skillsctl publish --dir ./git-conventional --version 1.0.0

  # Publish with tags and a changelog
  skillsctl publish \
    --dir ./git-conventional \
    --version 1.1.0 \
    --tag git --tag commits \
    --changelog "Add breaking-change detection"`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			pkg, err := skillpkg.PackDir(dirPath, includeHidden)
			if err != nil {
				return fmt.Errorf("pack %s: %w", dirPath, err)
			}
			content := pkg.Content
			reportFiles(cmd.ErrOrStderr(), pkg)

			name, description, err = publishMetadata(cmd.ErrOrStderr(), content, name, description)
			if err != nil {
				return err
			}

			client := getClientCtx(cmd.Context())

			limits, err := client.GetLimits(cmd.Context())
			if err != nil {
				limits = skillpkg.DefaultLimits()
			}
			if limits.MaxPackedBytes > 0 && int64(len(content)) > limits.MaxPackedBytes {
				return fmt.Errorf("packed skill is %d bytes, server limit is %d", len(content), limits.MaxPackedBytes)
			}

			_, ver, err := client.PublishSkill(cmd.Context(), name, version, description, changelog, tags, content)
			if err != nil {
				return mapPublishError(err, name, version)
			}

			if ver.Digest != "" {
				fmt.Fprintf(cmd.OutOrStdout(), "Published %s@%s (%s)\n", name, version, ver.Digest)
			} else {
				fmt.Fprintf(cmd.OutOrStdout(), "Published %s@%s\n", name, version)
			}
			return nil
		},
	}

	publishCmd.Flags().StringVar(&name, "name", "", "Skill name (lowercase, 2-64 chars, alphanumeric and hyphens); defaults to the SKILL.md frontmatter name, which it must match")
	publishCmd.Flags().StringVar(&version, "version", "", "Semantic version, e.g. 1.0.0; must be unique for this skill")
	publishCmd.Flags().StringVar(&description, "description", "", "Short description shown in 'skillsctl explore'; defaults to the SKILL.md frontmatter description")
	publishCmd.Flags().StringVar(&dirPath, "dir", "", "Path to the skill directory; must contain SKILL.md at its root")
	publishCmd.Flags().StringSliceVar(&tags, "tag", nil, "Tag for filtering in 'explore' (repeatable)")
	publishCmd.Flags().StringVar(&changelog, "changelog", "", "Release notes for this version")

	publishCmd.Flags().BoolVar(&includeHidden, "include-hidden", false, "Also package files and directories whose name starts with a dot, such as .env and .git")

	_ = publishCmd.MarkFlagRequired("version")
	_ = publishCmd.MarkFlagRequired("dir")

	root.AddCommand(publishCmd)
}

// reportFiles lists what is about to be uploaded, because it cannot be changed
// afterwards. Names are quoted if they contain control characters.
func reportFiles(w io.Writer, pkg *skillpkg.Package) {
	fmt.Fprintf(w, "Packaging %d file(s):\n", len(pkg.Files))
	for _, name := range pkg.Files {
		fmt.Fprintf(w, "  %s\n", printable(name))
	}
	if len(pkg.Skipped) > 0 {
		fmt.Fprintln(w, "Skipping hidden files (use --include-hidden to publish them):")
		for _, name := range pkg.Skipped {
			fmt.Fprintf(w, "  %s\n", printable(name))
		}
	}
}

func printable(name string) string {
	if q := strconv.Quote(name); q != `"`+name+`"` {
		return q
	}
	return name
}

// publishMetadata fills in the name and description that were not passed as
// flags from the SKILL.md frontmatter. Frontmatter problems are only fatal here
// when a value is missing; whether the content may be published is the server's
// decision.
func publishMetadata(warn io.Writer, content []byte, name, description string) (string, string, error) {
	skillMd, err := skillpkg.ReadSkillMd(content)
	if err != nil {
		return "", "", err
	}
	fm, err := skillpkg.ParseFrontmatter(skillMd)
	if err != nil && (name == "" || description == "") {
		return "", "", fmt.Errorf("cannot read the skill's name and description: %w", err)
	}

	if name == "" {
		name = fm.Name
	}
	if name == "" {
		return "", "", errors.New("skill has no name: set it in the SKILL.md frontmatter")
	}
	if description == "" {
		description = fm.Description
	}
	if description == "" {
		return "", "", errors.New("skill has no description: set it in the SKILL.md frontmatter")
	}
	if fm.Name != "" && name != fm.Name {
		fmt.Fprintf(warn, "Warning: --name %q differs from the SKILL.md frontmatter name %q; they must match\n", name, fm.Name)
	}
	if fm.Description != "" && description != fm.Description {
		fmt.Fprintln(warn, "Warning: --description differs from the SKILL.md frontmatter; agents read the frontmatter once the skill is installed")
	}
	return name, description, nil
}

func mapPublishError(err error, name, version string) error {
	var connectErr *connect.Error
	if !errors.As(err, &connectErr) {
		return err
	}
	switch connectErr.Code() {
	case connect.CodeAlreadyExists:
		return fmt.Errorf("version %s of %s already exists", version, name)
	case connect.CodeUnauthenticated:
		return fmt.Errorf("not authenticated. Run 'skillsctl auth login' first")
	case connect.CodePermissionDenied:
		return fmt.Errorf("permission denied. You are not the owner of this skill")
	case connect.CodeInvalidArgument:
		return fmt.Errorf("%s", connectErr.Message())
	default:
		return fmt.Errorf("error: %s", connectErr.Message())
	}
}
