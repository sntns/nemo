package stack

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/next/cli/command"
	"github.com/sntns/nemo/next/cli/command/completion"
)

type inspectOptions struct {
	name   string
	output command.OutputOptions
}

func newInspectCommand(nemoCli *command.NemoCli) *cobra.Command {
	var opts inspectOptions

	cmd := &cobra.Command{
		Use:               "inspect [NAME]",
		Short:             "Print the saved manifest of a stack, by default the current one",
		Args:              command.RequiresRangeArgs(0, 1),
		ValidArgsFunction: completion.StackNames(nemoCli),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				opts.name = args[0]
			}
			err := runInspect(cmd.Context(), nemoCli, opts)
			return opts.output.HandleError(nemoCli, err)
		},
	}

	opts.output.AddFormatFlag(cmd.Flags())
	return cmd
}

func runInspect(ctx context.Context, nemoCli *command.NemoCli, opts inspectOptions) error {
	stack, err := nemoCli.GetStackWithManifest(ctx, command.StackOptions{Name: opts.name})
	if err != nil {
		return err
	}
	manifestYAML, err := stack.Manifest.Encode()
	if err != nil {
		return err
	}
	return opts.output.PrintResult(nemoCli, stack.Manifest, string(manifestYAML))
}
