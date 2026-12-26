package command

import (
	"strings"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/next/pkg/errdefs"
)

// NoArgs refuses any argument.
func NoArgs(cmd *cobra.Command, args []string) error {
	return RequiresRangeArgs(0, 0)(cmd, args)
}

// ExactArgs refuses any other number of arguments.
func ExactArgs(number int) cobra.PositionalArgs {
	return RequiresRangeArgs(number, number)
}

// RequiresRangeArgs refuses fewer than minArgs arguments, or more than maxArgs.
func RequiresRangeArgs(minArgs, maxArgs int) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if len(args) >= minArgs && len(args) <= maxArgs {
			return nil
		}
		_, argsUsage, ok := strings.Cut(cmd.Use, " ")
		if !ok {
			argsUsage = "no argument"
		}
		return errdefs.Errorf(errdefs.ErrInvalid, "wrong number of arguments for %q: expected %s, see %s --help", cmd.CommandPath(), argsUsage, cmd.CommandPath())
	}
}
