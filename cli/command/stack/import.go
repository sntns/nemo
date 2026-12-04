package stack

import (
	"cmp"
	"context"
	"errors"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/cli/command"
	"github.com/sntns/nemo/cli/command/stack/editor"
	"github.com/sntns/nemo/pkg/stack"
)

type importOptions struct {
	file   string
	name   string
	format string
	remote string
	yes    bool
}

func newImportCommand(nemoCli command.Cli) *cobra.Command {
	var opts importOptions
	cmd := &cobra.Command{
		Use:   "import FILE",
		Short: "Keep a stack from its manifest, YAML or JSON, and make it the current one",
		Long: `Keep a stack from its manifest, YAML or JSON, and make it the current one. In a
terminal, the editor opens on its review first: what the manifest misses is
marked, and can be completed before the stack is kept. --yes keeps it as it is.`,
		Example: `  nemo stack import stack.yaml --name staging
  nemo stack import stack.yaml --remote "oci:$PWD/build/bundles/{{ .Component }}.oci" --yes`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			opts.file = args[0]
			return runImport(cmd.Context(), nemoCli, opts)
		},
	}
	cmd.Flags().BoolVarP(&opts.yes, "yes", "y", false, "keep the manifest as it is, without the editor")
	cmd.Flags().StringVar(&opts.name, "name", "", "name of the stack, over the manifest's")
	cmd.Flags().StringVar(&opts.remote, "remote", "", "where the bundles given by version are, over the manifest's: where they were built or pushed")
	cmd.Flags().StringVar(&opts.format, "format", "", "format to keep it in, yaml or json (default: the file's)")
	return cmd
}

func runImport(ctx context.Context, nemoCli command.Cli, opts importOptions) error {
	imported, err := stack.Read(opts.file)
	if err != nil {
		return err
	}
	if opts.remote != "" {
		imported.Remote = opts.remote
	}
	if opts.name != "" {
		for i := range imported.Installations {
			imported.Installations[i].Stack = opts.name
		}
		imported.Name = opts.name
	}
	format := opts.format
	if format == "" {
		format = stack.YAML
		if filepath.Ext(opts.file) == ".json" {
			format = stack.JSON
		}
	}
	store, err := nemoCli.StackStore()
	if err != nil {
		return err
	}
	if !opts.yes && interactive(nemoCli, "", "") == nil {
		var saved bool
		if imported, saved, err = editor.Run(ctx, nemoCli, store, imported, editor.ModeImport); err != nil || !saved {
			return cmp.Or(err, errors.New("stack not imported"))
		}
	}
	return keep(nemoCli, store, imported, format, "kept")
}
