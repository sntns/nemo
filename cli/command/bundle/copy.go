package bundle

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/cli/command"
	"github.com/sntns/nemo/pkg/bundle"
)

type copyOptions struct {
	source      string
	destination string
}

func newCopyCommand(nemoCli command.Cli) *cobra.Command {
	var opts copyOptions
	return &cobra.Command{
		Use:   "copy SOURCE DESTINATION",
		Short: "Copy a bundle and its images, from an OCI layout to a registry for one",
		Example: `  nemo bundle copy oci:build/api.oci docker://registry.example.com/shop/api:1.4.0
  nemo bundle copy docker://registry.example.com/shop/api:1.4.0 oci:/media/usb/api.oci`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			opts.source, opts.destination = args[0], args[1]
			return runCopy(cmd.Context(), nemoCli, opts)
		},
	}
}

// runCopy copies a bundle and its images, as porter copy does.
func runCopy(ctx context.Context, _ command.Cli, opts copyOptions) error {
	source, err := bundle.ParseLocation(opts.source)
	if err != nil {
		return err
	}
	destination, err := bundle.ParseLocation(opts.destination)
	if err != nil {
		return err
	}
	_, err = bundle.Copy(ctx, source, destination)
	return err
}
