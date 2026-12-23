package cmd

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"connectrpc.com/connect"
	"github.com/spf13/cobra"

	"github.com/nebari-dev/skillsctl/cli/internal/api"
	skillsctlv1 "github.com/nebari-dev/skillsctl/gen/go/skillsctl/v1"
)

func addUnpublishCmd(root *cobra.Command) {
	var (
		reason string
		yes    bool
	)

	unpublishCmd := &cobra.Command{
		Use:   "unpublish <name[@version]>",
		Short: "Remove a skill, or one version of it, from the registry",
		Long: `Erase the content of a published version, or of every version if you don't name
one. Only the owner of the skill and admins of the registry can do this, and it
can't be undone. The version numbers can't be used again.

The registry keeps a record of each version, with who removed it, when and why.
Copies that people have installed stay on their machines, and backups of the
registry's database keep the content. If it contained a secret, replace the
secret.`,
		Example: `  # Asks before it removes anything
  skillsctl unpublish my-skill@1.2.0 --reason "contained a key"

  # Every version
  skillsctl unpublish my-skill

  # In a script
  skillsctl unpublish my-skill@1.2.0 --yes`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name, version := parseNameVersion(args[0])
			if err := validateSkillName(name); err != nil {
				return err
			}
			target := args[0]
			if version == "" && target != name {
				// Probably an empty variable in a script.
				return errors.New("name a version after the @, or leave out the @ to unpublish every version")
			}

			client := getClientCtx(cmd.Context(), cmd.ErrOrStderr())
			if !yes {
				if version == "" {
					if err := listVersions(cmd, client, name); err != nil {
						return err
					}
				}
				if err := confirm(cmd.InOrStdin(), cmd.ErrOrStderr(), fmt.Sprintf("Unpublish %s? This can't be undone.", target)); err != nil {
					return err
				}
			}

			unpublished, err := client.UnpublishSkill(cmd.Context(), name, version, reason)
			if err != nil {
				return mapUnpublishError(err, name, version)
			}
			if version == "" {
				// This can be more than the list above, if someone just published.
				target += ": " + versionNames(unpublished)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Unpublished %s.\n", target)
			fmt.Fprintln(cmd.ErrOrStderr(), "Installed copies and database backups still have the content. If it contained a secret, replace the secret.")
			return nil
		},
	}

	unpublishCmd.Flags().StringVar(&reason, "reason", "", "Why you are removing it; everyone who can read the registry sees this")
	unpublishCmd.Flags().BoolVar(&yes, "yes", false, "Don't ask for confirmation")

	root.AddCommand(unpublishCmd)
}

// listVersions shows what unpublishing the whole skill removes.
func listVersions(cmd *cobra.Command, client *api.Client, name string) error {
	_, left, err := client.GetSkill(cmd.Context(), name)
	if err != nil {
		return mapUnpublishError(err, name, "")
	}
	if len(left) == 0 {
		return describeUnpublished(name, &skillsctlv1.Unpublished{})
	}
	fmt.Fprintf(cmd.ErrOrStderr(), "This unpublishes every version of %s: %s\n", name, versionNames(left))
	return nil
}

func versionNames(versions []*skillsctlv1.SkillVersion) string {
	names := make([]string, len(versions))
	for i, v := range versions {
		names[i] = oneLine(v.Version)
	}
	return strings.Join(names, ", ")
}

// confirm returns an error unless the user answers yes.
func confirm(in io.Reader, out io.Writer, question string) error {
	if f, ok := in.(*os.File); ok {
		if info, err := f.Stat(); err != nil || info.Mode()&os.ModeCharDevice == 0 {
			return errors.New("cannot ask for confirmation, because the input is not a terminal. Use --yes to continue without it")
		}
	}
	fmt.Fprintf(out, "%s [y/N] ", question)
	answer, err := bufio.NewReader(in).ReadString('\n')
	if err != nil {
		fmt.Fprintln(out) // the answer did not end the line
		return errors.New("no answer, nothing was unpublished")
	}
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		return nil
	}
	return errors.New("nothing was unpublished")
}

func mapUnpublishError(err error, name, version string) error {
	switch connect.CodeOf(err) {
	case connect.CodePermissionDenied:
		return errors.New("permission denied. Only the owner of this skill or an admin can unpublish it")
	case connect.CodeUnimplemented:
		return errors.New("this registry does not support unpublishing")
	}
	return mapInstallError(err, name, version)
}

// describeUnpublished says what happened to a version that is gone.
func describeUnpublished(name string, u *skillsctlv1.Unpublished) error {
	if u.Version == nil {
		return fmt.Errorf("every version of %s was unpublished", name)
	}
	msg := fmt.Sprintf("%s@%s was unpublished", name, oneLine(u.Version.Version))
	if reason := oneLine(u.Version.UnpublishReason); reason != "" {
		msg += ": " + reason
	}
	return errors.New(msg)
}

func printUnpublished(w io.Writer, versions []*skillsctlv1.SkillVersion) {
	if len(versions) == 0 {
		return
	}
	fmt.Fprintln(w, "\nUnpublished:")
	width := 0
	for _, v := range versions {
		width = max(width, len(oneLine(v.Version)))
	}
	for _, v := range versions {
		fmt.Fprintf(w, "  %-*s  %s by %s", width, oneLine(v.Version), v.UnpublishedAt.AsTime().Format("2006-01-02"), oneLine(v.UnpublishedBy))
		if reason := oneLine(v.UnpublishReason); reason != "" {
			fmt.Fprintf(w, ": %s", reason)
		}
		fmt.Fprintln(w)
	}
}
