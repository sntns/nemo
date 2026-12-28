package stack

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/next/cli/command"
	"github.com/sntns/nemo/next/cli/command/completion"
	"github.com/sntns/nemo/next/pkg/engine"
)

type statusOptions struct {
	installations []string
	stack         command.StackOptions
	output        command.OutputOptions
	all           bool
}

// NewStatusCommand returns the "nemo status" command.
func NewStatusCommand(nemoCli *command.NemoCli) *cobra.Command {
	var opts statusOptions

	cmd := &cobra.Command{
		Use:   "status [INSTALLATION...]",
		Short: "Show the status of a stack: its installations, and the services that are not ready",
		Long: `Show the status of a stack: a line for each installation, then the services that are not ready.
SERVICES is how many services of the installation are ready, and STATE is Ready or Not ready.

nemo cannot see the services of a bundle that it did not build. It runs the action io.cnab.status,
or status, of this bundle, and STATE is what the bundle answers.`,
		Example: `  nemo status --stack shop
  nemo status -f shop.yaml web --all`,
		ValidArgsFunction: completion.InstallationNames(nemoCli),
		RunE: func(cmd *cobra.Command, args []string) error {
			opts.installations = args
			err := runStatus(cmd.Context(), nemoCli, opts)
			return opts.output.HandleError(nemoCli, err)
		},
	}

	flags := cmd.Flags()
	opts.stack.AddFlags(flags)
	flags.BoolVarP(&opts.all, "all", "a", false, "show all the services, and the installations that are uninstalled")
	opts.output.AddFormatFlag(flags)
	return cmd
}

func runStatus(ctx context.Context, nemoCli *command.NemoCli, opts statusOptions) error {
	stack, err := nemoCli.GetStackWithManifest(ctx, opts.stack)
	if err != nil {
		return err
	}
	nemoEngine, err := nemoCli.NewEngine()
	if err != nil {
		return err
	}
	stack, err = command.GetStackWithCurrentRecords(ctx, nemoEngine, stack)
	if err != nil {
		return err
	}
	report, err := nemoEngine.GetStatus(ctx, stack, engine.StatusOptions{Installations: opts.installations})
	if err != nil {
		return err
	}
	return opts.output.PrintResult(nemoCli, report, formatStatus(report, opts))
}
