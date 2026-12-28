package stack

import (
	"github.com/spf13/cobra"

	"github.com/sntns/nemo/next/cli/command"
	"github.com/sntns/nemo/next/cli/command/completion"
)

func newUseCommand(nemoCli *command.NemoCli) *cobra.Command {
	return &cobra.Command{
		Use:               "use NAME",
		Short:             "Choose the current stack, which the commands use without -f and --stack",
		Args:              command.ExactArgs(1),
		ValidArgsFunction: completion.StackNames(nemoCli),
		RunE: func(_ *cobra.Command, args []string) error {
			return nemoCli.ManifestStore().SetCurrent(args[0])
		},
	}
}
