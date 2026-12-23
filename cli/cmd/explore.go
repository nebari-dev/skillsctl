package cmd

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	skillsctlv1 "github.com/nebari-dev/skillsctl/gen/go/skillsctl/v1"
	"github.com/nebari-dev/skillsctl/internal/skillpkg"
)

func addExploreCmd(root *cobra.Command) {
	var tags []string
	var source string

	exploreCmd := &cobra.Command{
		Use:   "explore",
		Short: "Browse available skills",
		Example: `  # List every skill in the registry
  skillsctl explore

  # Filter by tag (repeatable; matches any)
  skillsctl explore --tag go --tag testing

  # Only show skills published directly to this registry
  skillsctl explore --source internal`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client := getClientCtx(cmd.Context(), cmd.ErrOrStderr())

			sourceFilter := skillsctlv1.SkillSource_SKILL_SOURCE_UNSPECIFIED
			switch source {
			case "internal":
				sourceFilter = skillsctlv1.SkillSource_SKILL_SOURCE_INTERNAL
			case "external":
				sourceFilter = skillsctlv1.SkillSource_SKILL_SOURCE_FEDERATED
			}

			skills, err := client.ListSkills(context.Background(), tags, sourceFilter)
			if err != nil {
				return fmt.Errorf("failed to list skills: %w", err)
			}

			printSkillTable(cmd.OutOrStdout(), skills)
			return nil
		},
	}

	exploreCmd.Flags().StringSliceVar(&tags, "tag", nil, "Filter by tag; repeat to match any of several tags")
	exploreCmd.Flags().StringVar(&source, "source", "all", "Filter by source: internal, external, or all")

	showCmd := &cobra.Command{
		Use:   "show <name>",
		Short: "Show skill details and version history",
		Example: `  # Metadata and version history
  skillsctl explore show git-commit

  # Include the rendered SKILL.md content
  skillsctl explore show git-commit --verbose`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := getClientCtx(cmd.Context(), cmd.ErrOrStderr())
			skill, versions, err := client.GetSkill(context.Background(), args[0])
			if err != nil {
				return fmt.Errorf("skill not found: %w", err)
			}
			printSkillDetail(cmd.OutOrStdout(), skill, versions)

			verbose, _ := cmd.Flags().GetBool("verbose")
			if verbose {
				content, _, err := client.GetSkillContent(cmd.Context(), args[0], "", "")
				if err != nil {
					fmt.Fprintf(cmd.ErrOrStderr(), "Warning: could not fetch content: %v\n", err)
				} else {
					display := content
					if skillpkg.IsTarball(content) {
						if err := skillpkg.Validate(content, skillpkg.DefaultLimits()); err != nil {
							fmt.Fprintf(cmd.ErrOrStderr(), "Warning: skipping skill content: %v\n", err)
							display = nil
						} else if md, err := skillpkg.ReadSkillMd(content); err == nil {
							display = md
						}
					}
					fmt.Fprintln(cmd.OutOrStdout(), "\n--- Content ---")
					fmt.Fprintln(cmd.OutOrStdout(), string(display))
				}
			}
			return nil
		},
	}
	showCmd.Flags().BoolP("verbose", "v", false, "Include the SKILL.md content (multi-file skills are extracted first)")

	exploreCmd.AddCommand(showCmd)
	root.AddCommand(exploreCmd)
}

func printSkillTable(w io.Writer, skills []*skillsctlv1.Skill) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "SOURCE\tNAME\tOWNER\tTAGS\tVERSION")
	for _, s := range skills {
		src := "internal"
		if s.Source == skillsctlv1.SkillSource_SKILL_SOURCE_FEDERATED {
			src = "external"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n",
			src, s.Name, s.Owner, strings.Join(s.Tags, ","), s.LatestVersion)
	}
	_ = tw.Flush()
}

func printSkillDetail(w io.Writer, skill *skillsctlv1.Skill, versions []*skillsctlv1.SkillVersion) {
	fmt.Fprintf(w, "Name:        %s\n", skill.Name)
	fmt.Fprintf(w, "Description: %s\n", skill.Description)
	fmt.Fprintf(w, "Owner:       %s\n", skill.Owner)
	fmt.Fprintf(w, "Tags:        %s\n", strings.Join(skill.Tags, ", "))
	fmt.Fprintf(w, "Version:     %s\n", skill.LatestVersion)

	src := "internal"
	if skill.Source == skillsctlv1.SkillSource_SKILL_SOURCE_FEDERATED {
		src = fmt.Sprintf("external (%s)", skill.MarketplaceId)
	}
	fmt.Fprintf(w, "Source:      %s\n", src)

	if len(versions) > 0 {
		fmt.Fprintln(w, "\nVersions:")
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		for _, v := range versions {
			if v.Digest == "" {
				fmt.Fprintf(tw, "  %s\n", v.Version)
				continue
			}
			fmt.Fprintf(tw, "  %s\t%s\n", v.Version, v.Digest)
		}
		_ = tw.Flush()
	}
}
