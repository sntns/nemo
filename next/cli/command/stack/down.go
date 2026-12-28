package stack

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/next/cli/command"
	"github.com/sntns/nemo/next/cli/command/completion"
	"github.com/sntns/nemo/next/pkg/engine"
	"github.com/sntns/nemo/next/pkg/errdefs"
)

type downOptions struct {
	installations []string
	stack         command.StackOptions
	inputs        command.InputOptions
	lock          command.LockOptions
	output        command.OutputOptions
	dryRun        bool
	removeVolumes bool
	removeImages  string
}

// NewDownCommand returns the "nemo down" command.
func NewDownCommand(nemoCli *command.NemoCli) *cobra.Command {
	var opts downOptions

	cmd := &cobra.Command{
		Use:   "down [INSTALLATION...]",
		Short: "Uninstall a stack, or only the given installations",
		Long: `Uninstall a stack, or only the given installations. The manifest and the records of the stack stay:
nemo up installs it again, and nemo stack rm removes them. The volumes stay too, unless --volumes
is given.`,
		Example: `  nemo down -f shop.yaml
  nemo down --stack shop --volumes`,
		Args:              cobra.ArbitraryArgs,
		ValidArgsFunction: completion.InstallationNames(nemoCli),
		RunE: func(cmd *cobra.Command, args []string) error {
			opts.installations = args
			err := runDown(cmd.Context(), nemoCli, opts)
			return opts.output.HandleError(nemoCli, command.AddUnlockHint(err, opts.stack.File))
		},
	}
	opts.stack.AddFlags(cmd.Flags())
	opts.inputs.AddFlags(cmd.Flags())
	cmd.Flags().BoolVar(&opts.dryRun, "dry-run", false, "print the plan without changing anything")
	cmd.Flags().BoolVarP(&opts.removeVolumes, "volumes", "v", false, "also remove the volumes, with their data")
	cmd.Flags().StringVar(&opts.removeImages, "rmi", "", "remove the images too; the only value is `all`")
	opts.lock.AddFlags(cmd.Flags())
	opts.output.AddFlags(cmd.Flags())
	opts.output.AddAllServicesFlag(cmd.Flags())

	return cmd
}

func runDown(ctx context.Context, nemoCli *command.NemoCli, opts downOptions) error {
	if opts.removeImages != "" && opts.removeImages != "all" {
		return errdefs.Errorf(errdefs.ErrInvalid, "invalid --rmi %s: must be all", opts.removeImages)
	}
	stack, err := nemoCli.GetStackWithManifest(ctx, opts.stack)
	if err != nil {
		return err
	}
	nemoEngine, err := nemoCli.NewEngine(opts.lock.EngineOption())
	if err != nil {
		return err
	}
	callerInputs, err := opts.inputs.ParseCallerInputs()
	if err != nil {
		return err
	}
	progressPrinter := opts.output.NewProgressPrinter(nemoCli)
	if opts.stack.File == "" && !opts.dryRun {
		unlockManifest, err := nemoCli.LockManifest(ctx, stack.Manifest.Name, "down", opts.lock, progressPrinter)
		if err != nil {
			return err
		}
		defer unlockManifest()
		// Another command may have changed the manifest before this one took the lock.
		stack, err = nemoCli.GetStackWithManifest(ctx, command.StackOptions{Name: stack.Manifest.Name})
		if err != nil {
			return err
		}
	}

	engineOptions := engine.DownOptions{
		Events:        progressPrinter,
		Installations: opts.installations,
		CallerInputs:  callerInputs,
		RemoveVolumes: opts.removeVolumes,
		RemoveImages:  opts.removeImages == "all",
	}

	if opts.dryRun {
		homeStack, homeLocation, isFound, err := command.FindRecordsToMove(ctx, nemoEngine, stack)
		if err != nil {
			return err
		}
		if isFound {
			opts.output.PrintWarning(nemoCli, stack.Manifest.Name, fmt.Sprintf("the records are still in %s: the next nemo up or nemo down will move them to the location in the manifest", homeLocation))
			stack = homeStack
		}
		downPlan, err := nemoEngine.PlanDown(ctx, stack, engineOptions)
		if err != nil {
			return err
		}
		return opts.output.PrintResult(nemoCli, downPlan, downPlan.String())
	}

	if err := command.MoveHomeRecords(ctx, nemoEngine, stack, "down", progressPrinter); err != nil {
		return err
	}
	downResult, err := nemoEngine.Down(ctx, stack, engineOptions)
	if err != nil {
		return err
	}
	return opts.output.PrintJSONResult(nemoCli, downResult)
}
