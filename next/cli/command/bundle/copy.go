package bundle

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/next/cli/command"
	"github.com/sntns/nemo/next/pkg/engine"
)

type copyOptions struct {
	source      string
	destination string
	output      command.OutputOptions
}

func newCopyCommand(nemoCli *command.NemoCli) *cobra.Command {
	var opts copyOptions

	cmd := &cobra.Command{
		Use:   "copy SOURCE DESTINATION",
		Short: "Copy a bundle and its images, for example from an OCI layout to a registry",
		Long: `Copy a bundle and its images without changing them: the digest of the bundle stays the same.

SOURCE is ` + command.BundleAddressForms + `.
A bundle.json cannot be copied: it does not have the images.

DESTINATION is docker://REPOSITORY[:TAG] or oci:PATH[:TAG]. Without TAG, the tag is the version of
the bundle. The command prints the address of the copy.`,
		Example: `  nemo bundle copy oci:build/api.oci docker://registry.example.com/shop/api:1.4.0
  nemo bundle copy docker://registry.example.com/shop/api:1.4.0 oci:/media/usb/api.oci`,
		Args: command.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			opts.source, opts.destination = args[0], args[1]
			err := runCopy(cmd.Context(), nemoCli, opts)
			return opts.output.HandleError(nemoCli, err)
		},
	}

	opts.output.AddFlags(cmd.Flags())
	return cmd
}

type copyResult struct {
	Address string `json:"address"`
}

func runCopy(ctx context.Context, nemoCli *command.NemoCli, opts copyOptions) error {
	nemoEngine, err := nemoCli.NewEngine()
	if err != nil {
		return err
	}
	source := command.ResolveBundleAddress(opts.source)
	address, err := nemoEngine.CopyBundle(ctx, source, opts.destination, engine.CopyOptions{
		Events: opts.output.NewProgressPrinter(nemoCli),
	})
	if err != nil {
		return err
	}
	return opts.output.PrintResult(nemoCli, copyResult{Address: address}, address+"\n")
}
