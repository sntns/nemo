package stack

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/next/cli/command"
)

func newInspectCommand(nemoCli *command.NemoCli) *cobra.Command {
	var opts command.StackOptions

	return &cobra.Command{
		Use:   "inspect [NAME]",
		Short: "Print the saved manifest of a stack, by default the current one",
		Args:  command.RequiresRangeArgs(0, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				opts.Name = args[0]
			}
			return runInspect(cmd.Context(), nemoCli, opts)
		},
	}
}

func runInspect(ctx context.Context, nemoCli *command.NemoCli, opts command.StackOptions) error {
	stack, err := nemoCli.GetStackWithManifest(ctx, opts)
	if err != nil {
		return err
	}
	data, err := stack.Manifest.Encode()
	if err != nil {
		return err
	}
	_, err = nemoCli.Out().Write(data)
	return err
}
