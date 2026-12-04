package stack

import (
	"github.com/spf13/cobra"

	"github.com/sntns/nemo/cli/command"
	"github.com/sntns/nemo/cli/command/completion"
)

func newUseCommand(nemoCli command.Cli) *cobra.Command {
	return &cobra.Command{
		Use:               "use NAME",
		ValidArgsFunction: completion.Stacks(nemoCli),
		Short:             "Make a stack the current one, which up and down act on",
		Args:              cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runUse(nemoCli, args[0])
		},
	}
}

func runUse(nemoCli command.Cli, name string) error {
	store, err := nemoCli.StackStore()
	if err != nil {
		return err
	}
	return store.Use(name)
}
