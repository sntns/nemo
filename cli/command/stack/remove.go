package stack

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/cli/command"
	"github.com/sntns/nemo/cli/command/completion"
	"github.com/sntns/nemo/pkg/storage/file"
)

func newRemoveCommand(nemoCli command.Cli) *cobra.Command {
	return &cobra.Command{
		Use:               "remove NAME",
		ValidArgsFunction: completion.Stacks(nemoCli),
		Short:             "Forget a stack, its manifest and its installations' records, once nothing of it is installed",
		Args:              cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runRemove(cmd.Context(), nemoCli, args[0])
		},
	}
}

func runRemove(ctx context.Context, nemoCli command.Cli, name string) error {
	store, err := nemoCli.StackStore()
	if err != nil {
		return err
	}
	home, err := nemoCli.Home()
	if err != nil {
		return err
	}
	installations, err := file.New(home).ListInstallations(ctx, name)
	if err != nil {
		return err
	}
	for _, installation := range installations {
		if !installation.IsUninstalled() {
			return fmt.Errorf("stack %s has installations: nemo down --stack %s first", name, name)
		}
	}
	return store.Remove(name)
}
