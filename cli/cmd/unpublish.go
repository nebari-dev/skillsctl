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

	skillsctlv1 "github.com/nebari-dev/skillsctl/gen/go/skillsctl/v1"
)

func addUnpublishCmd(root *cobra.Command) {
	var (
		reason string
		yes    bool
	)

	unpublishCmd := &cobra.Command{
		Use:   "unpublish <name@version>",
		Short: "Remove a version of your skill from the registry",
		Long: `Erase the content of a published version. Only the owner of the skill can do
this, and it can't be undone. The version number can't be used again.

The registry keeps a record of the version, with who removed it, when and why.
Copies that people have installed stay on their machines, and backups of the
registry's database keep the content. If it contained a secret, replace the
secret.`,
		Example: `  # Asks before it removes anything
  skillsctl unpublish my-skill@1.2.0 --reason "contained a key"

  # In a script
  skillsctl unpublish my-skill@1.2.0 --yes`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name, version := parseNameVersion(args[0])
			if err := validateSkillName(name); err != nil {
				return err
			}
			if version == "" {
				return fmt.Errorf("name a version, for example %s@1.2.0", name)
			}

			target := name + "@" + version
			if !yes {
				if err := confirm(cmd.InOrStdin(), cmd.ErrOrStderr(), fmt.Sprintf("Unpublish %s? This can't be undone.", target)); err != nil {
					return err
				}
			}

			client := getClientCtx(cmd.Context(), cmd.ErrOrStderr())
			if _, err := client.UnpublishSkill(cmd.Context(), name, version, reason); err != nil {
				return mapUnpublishError(err, name, version)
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
		return errors.New("permission denied. You are not the owner of this skill")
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
