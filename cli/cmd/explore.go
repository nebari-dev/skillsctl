package cmd

import (
	"context"
	"fmt"
	"io"
	"slices"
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

  # List the files and print the content of SKILL.md
  skillsctl explore show git-commit --verbose`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := getClientCtx(cmd.Context(), cmd.ErrOrStderr())
			resp, err := client.GetSkillHistory(context.Background(), args[0])
			if err != nil {
				return fmt.Errorf("skill not found: %w", err)
			}
			printSkillDetail(cmd.OutOrStdout(), resp.Skill, resp.Versions)
			printUnpublished(cmd.OutOrStdout(), resp.UnpublishedVersions)

			verbose, _ := cmd.Flags().GetBool("verbose")
			if verbose {
				content, ver, err := client.PreviewSkillContent(cmd.Context(), args[0])
				if err != nil {
					fmt.Fprintf(cmd.ErrOrStderr(), "Warning: could not fetch content: %v\n", err)
				} else {
					fmt.Fprintf(cmd.OutOrStdout(), "\nShowing %s@%s (%s)\n", args[0], oneLine(ver.GetVersion()), skillpkg.Digest(content))
					display := content
					if skillpkg.IsTarball(content) {
						if err := skillpkg.Validate(content, registryLimits(cmd.Context(), client)); err != nil {
							fmt.Fprintf(cmd.ErrOrStderr(), "Warning: skipping skill content: %v\n", err)
							display = nil
						} else if md, err := skillpkg.ReadSkillMd(content); err == nil {
							display = md
							printFiles(cmd.OutOrStdout(), content)
						}
					}
					fmt.Fprintln(cmd.OutOrStdout(), "\n--- Content ---")
					fmt.Fprintln(cmd.OutOrStdout(), strings.TrimPrefix(string(display), "\ufeff"))
				}
			}
			return nil
		},
	}
	showCmd.Flags().BoolP("verbose", "v", false, "List the files and print the content of SKILL.md")

	exploreCmd.AddCommand(showCmd)
	root.AddCommand(exploreCmd)
}

// printFiles lists what else a skill installs. It runs before the content is
// printed, so that the content cannot pass for the list.
func printFiles(w io.Writer, tarball []byte) {
	files, err := skillpkg.ListFiles(tarball)
	if err != nil {
		return // the caller has validated the tarball
	}
	fmt.Fprintf(w, "\nFiles (%d):\n", len(files))
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, f := range files {
		note := ""
		if f.Executable {
			note = "\texecutable"
		}
		fmt.Fprintf(tw, "  %s\t%d bytes%s\n", fileName(f.Name), f.Size, note)
	}
	_ = tw.Flush()
}

func printSkillTable(w io.Writer, skills []*skillsctlv1.Skill) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	// Servers up to 0.3.2 always send 0, which does not mean that nobody installs.
	counted := slices.ContainsFunc(skills, func(s *skillsctlv1.Skill) bool { return s.InstallCount > 0 })
	header := "SOURCE\tNAME\tOWNER\tTAGS\tVERSION"
	if counted {
		header += "\tINSTALLS"
	}
	fmt.Fprintln(tw, header)
	for _, s := range skills {
		src := "internal"
		if s.Source == skillsctlv1.SkillSource_SKILL_SOURCE_FEDERATED {
			src = "external"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s",
			src, oneLine(s.Name), oneLine(s.Owner), oneLine(strings.Join(s.Tags, ",")), oneLine(s.LatestVersion))
		if counted {
			fmt.Fprintf(tw, "\t%d", s.InstallCount)
		}
		fmt.Fprintln(tw)
	}
	_ = tw.Flush()
}

func printSkillDetail(w io.Writer, skill *skillsctlv1.Skill, versions []*skillsctlv1.SkillVersion) {
	fmt.Fprintf(w, "Name:        %s\n", oneLine(skill.Name))
	fmt.Fprintf(w, "Description: %s\n", oneLine(skill.Description))
	fmt.Fprintf(w, "Owner:       %s\n", oneLine(skill.Owner))
	fmt.Fprintf(w, "Tags:        %s\n", oneLine(strings.Join(skill.Tags, ", ")))
	fmt.Fprintf(w, "Version:     %s\n", oneLine(skill.LatestVersion))
	if skill.InstallCount > 0 {
		fmt.Fprintf(w, "Installs:    %d\n", skill.InstallCount)
	}

	src := "internal"
	if skill.Source == skillsctlv1.SkillSource_SKILL_SOURCE_FEDERATED {
		src = fmt.Sprintf("external (%s)", oneLine(skill.MarketplaceId))
	}
	fmt.Fprintf(w, "Source:      %s\n", src)

	if len(versions) > 0 {
		fmt.Fprintln(w, "\nVersions:")
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		for _, v := range versions {
			if v.Digest == "" {
				fmt.Fprintf(tw, "  %s\n", oneLine(v.Version))
				continue
			}
			fmt.Fprintf(tw, "  %s\t%s\n", oneLine(v.Version), oneLine(v.Digest))
		}
		_ = tw.Flush()
	}
}
