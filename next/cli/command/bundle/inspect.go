package bundle

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/next/cli/command"
)

type inspectOptions struct {
	bundle string
	output command.OutputOptions
}

func newInspectCommand(nemoCli *command.NemoCli) *cobra.Command {
	var opts inspectOptions

	cmd := &cobra.Command{
		Use:   "inspect BUNDLE",
		Short: "Show the parameters, credentials, outputs, actions, dependencies and images of a bundle",
		Long: `Show the parameters, credentials, outputs, actions, dependencies and images of a bundle.

BUNDLE is ` + command.BundleAddressForms + `.`,
		Example: `  nemo bundle inspect registry.example.com/shop/api:1.4.0
  nemo bundle inspect oci:build/api.oci
  nemo bundle inspect ./bundle.json --format json`,
		Args: command.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			opts.bundle = args[0]
			err := runInspect(cmd.Context(), nemoCli, opts)
			return opts.output.HandleError(nemoCli, err)
		},
	}

	opts.output.AddFormatFlag(cmd.Flags())
	return cmd
}

func runInspect(ctx context.Context, nemoCli *command.NemoCli, opts inspectOptions) error {
	nemoEngine, err := nemoCli.NewEngine()
	if err != nil {
		return err
	}
	info, err := nemoEngine.InspectBundle(ctx, command.ResolveBundleAddress(opts.bundle))
	if err != nil {
		return err
	}
	return opts.output.PrintResult(nemoCli, info, formatBundleInfo(info))
}
