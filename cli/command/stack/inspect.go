package stack

import (
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/cli/command"
	"github.com/sntns/nemo/cli/command/completion"
	"github.com/sntns/nemo/pkg/stack"
)

type inspectOptions struct {
	name   string
	format string
}

func newInspectCommand(nemoCli command.Cli) *cobra.Command {
	var opts inspectOptions
	cmd := &cobra.Command{
		Use:               "inspect [NAME]",
		ValidArgsFunction: completion.Stacks(nemoCli),
		Short:             "Print the manifest of a stack, the current one by default",
		Args:              cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			opts.name = optional(args)
			return runInspect(nemoCli, opts)
		},
	}
	cmd.Flags().StringVar(&opts.format, "format", "", "yaml or json (default: the manifest's)")
	return cmd
}

func runInspect(nemoCli command.Cli, opts inspectOptions) error {
	inspected, err := nemoCli.Stack("", opts.name)
	if err != nil {
		return err
	}
	format := opts.format
	if format == "" {
		store, err := nemoCli.StackStore()
		if err != nil {
			return err
		}
		path, err := store.Path(inspected.Name)
		if err != nil {
			return err
		}
		format = filepath.Ext(path)[1:]
	}
	data, err := stack.Encode(inspected, format)
	if err != nil {
		return err
	}
	_, err = nemoCli.Out().Write(data)
	return err
}
