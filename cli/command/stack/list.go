package stack

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/cli/command"
)

func newListCommand(nemoCli command.Cli) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List the stacks, the current one marked",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runList(nemoCli)
		},
	}
}

func runList(nemoCli command.Cli) error {
	store, err := nemoCli.StackStore()
	if err != nil {
		return err
	}
	names, err := store.List()
	if err != nil {
		return err
	}
	current, err := store.Current()
	for _, name := range names {
		mark := " "
		if name == current {
			mark = "*"
		}
		fmt.Fprintln(nemoCli.Out(), mark, name)
	}
	return err
}
