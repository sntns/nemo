package command

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/next/pkg/errdefs"
)

// NewGroupCommand returns a command that only has subcommands. It prints its
// help when it is called alone, and refuses an unknown subcommand.
func NewGroupCommand(use, short string, subcommands ...*cobra.Command) *cobra.Command {
	group := &cobra.Command{
		Use:                   use,
		Short:                 short,
		Args:                  validateSubcommand,
		DisableFlagsInUseLine: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	// Report an unknown subcommand before an unknown flag.
	group.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		if cmd == group && cmd.Flags().NArg() > 0 {
			return validateSubcommand(cmd, cmd.Flags().Args())
		}
		return err
	})
	group.AddCommand(subcommands...)
	return group
}

// validateSubcommand refuses the name of an unknown subcommand, and suggests
// those that are close to it.
func validateSubcommand(cmd *cobra.Command, args []string) error {
	if len(args) == 0 {
		return nil
	}
	message := fmt.Sprintf("unknown command %q for %q", args[0], cmd.CommandPath())
	// The default distance of two would match any other name of three letters.
	cmd.SuggestionsMinimumDistance = min(2, len(args[0])/2)
	if suggestions := cmd.SuggestionsFor(args[0]); len(suggestions) > 0 {
		message += "\n\nDid you mean this?\n\t" + strings.Join(suggestions, "\n\t") + "\n"
	}
	return errdefs.Errorf(errdefs.ErrInvalid, "%s", message)
}
