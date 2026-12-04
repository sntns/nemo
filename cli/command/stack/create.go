package stack

import (
	"cmp"
	"context"
	"errors"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/cli/command"
	"github.com/sntns/nemo/cli/command/stack/editor"
	"github.com/sntns/nemo/pkg/stack"
)

type createOptions struct {
	name   string
	format string
}

func newCreateCommand(nemoCli command.Cli) *cobra.Command {
	var opts createOptions
	cmd := &cobra.Command{
		Use:   "create [NAME]",
		Short: "Create a stack in the editor: its bundles, its target, and the parameters and credentials they declare",
		Long: `Create a stack in the editor, and make it the current one. The bundles come
from a directory of OCI layouts or from a registry; the editor then asks for
the target, the volume types they use, and the parameters and the credentials
they declare, one at a time, and reviews the stack before saving it.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			opts.name = optional(args)
			return runCreate(cmd.Context(), nemoCli, opts)
		},
	}
	cmd.Flags().StringVar(&opts.format, "format", stack.YAML, "format to keep it in, yaml or json")
	return cmd
}

func runCreate(ctx context.Context, nemoCli command.Cli, opts createOptions) error {
	if err := interactive(nemoCli, "nemo stack create", "write the manifest and nemo stack import it"); err != nil {
		return err
	}
	store, err := nemoCli.StackStore()
	if err != nil {
		return err
	}
	created, saved, err := editor.Run(ctx, nemoCli, store, stack.Stack{Name: opts.name}, editor.ModeCreate)
	if err != nil || !saved {
		return cmp.Or(err, errors.New("stack not created"))
	}
	return keep(nemoCli, store, created, opts.format, "written")
}
