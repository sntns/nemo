package stack

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/cli/command"
	"github.com/sntns/nemo/cli/command/completion"
	"github.com/sntns/nemo/pkg/engine"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/plan"
)

type upOptions struct {
	installations []string
	stack         command.StackOptions
	inputs        command.InputOptions
	lock          command.LockOptions
	parallel      command.ParallelOptions
	output        command.OutputOptions
	dryRun        bool
	forceRecreate bool
}

// NewUpCommand returns the "nemo up" command.
func NewUpCommand(nemoCli *command.NemoCli) *cobra.Command {
	var opts upOptions

	cmd := &cobra.Command{
		Use:   "up [INSTALLATION...]",
		Short: "Install and upgrade the installations of a stack, and uninstall those removed from the manifest",
		Long: `Install and upgrade the installations of a stack, and uninstall those removed from the manifest.
With INSTALLATION, only the given ones are installed or upgraded. The manifest of a stack is a
YAML file such as this one:

  schemaVersion: 1
  name: shop
  target:
    orchestrator: compose
  installations:
    - name: api
      bundle:
        repository: registry.example.com/shop/api
        version: 1.4.0`,
		Example: `  nemo up -f shop.yaml
  nemo up api --param log-level=debug
  nemo up --stack shop --dry-run --format json`,
		Args:              cobra.ArbitraryArgs,
		ValidArgsFunction: completion.ManifestInstallationNames(nemoCli),
		RunE: func(cmd *cobra.Command, args []string) error {
			opts.installations = args
			err := runUp(cmd.Context(), nemoCli, opts)
			return opts.output.HandleError(nemoCli, command.AddUnlockHint(err, opts.stack.File))
		},
	}
	opts.stack.AddFlags(cmd.Flags())
	opts.inputs.AddFlags(cmd.Flags())
	cmd.Flags().BoolVar(&opts.dryRun, "dry-run", false, "print the plan without changing anything")
	cmd.Flags().BoolVar(&opts.forceRecreate, "force-recreate", false, "restart the services even if nothing changed")
	opts.lock.AddFlags(cmd.Flags())
	opts.parallel.AddFlags(cmd.Flags())
	opts.output.AddFlags(cmd.Flags())
	opts.output.AddAllServicesFlag(cmd.Flags())

	return cmd
}

func runUp(ctx context.Context, nemoCli *command.NemoCli, opts upOptions) error {
	parallelOption, err := opts.parallel.EngineOption()
	if err != nil {
		return err
	}
	stack, err := nemoCli.GetStackWithManifest(ctx, opts.stack)
	if err != nil {
		return err
	}
	nemoEngine, err := nemoCli.NewEngine(opts.lock.EngineOption(), parallelOption)
	if err != nil {
		return err
	}
	callerInputs, err := opts.inputs.ParseCallerInputs()
	if err != nil {
		return err
	}
	progressPrinter := command.NewWarningExplainer(opts.output.NewProgressPrinter(nemoCli), opts.stack)
	if opts.stack.File == "" && !opts.dryRun {
		unlockManifest, err := nemoCli.LockManifest(ctx, stack.Manifest.Name, "up", opts.lock, progressPrinter)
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

	installationsToRecreate := []string{}
	if opts.forceRecreate {
		installationsToRecreate = opts.installations
		if len(opts.installations) == 0 {
			for _, installation := range stack.Manifest.Installations {
				if installation.External == nil {
					installationsToRecreate = append(installationsToRecreate, installation.Name)
				}
			}
		}
	}

	engineOptions := engine.UpOptions{
		Events:        progressPrinter,
		Installations: opts.installations,
		Policy:        plan.PolicyConverge,
		CallerInputs:  callerInputs,
		ForceRecreate: installationsToRecreate,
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
		upPlan, err := nemoEngine.PlanUp(ctx, stack, engineOptions)
		if err != nil {
			return err
		}
		upPlan.Warnings = upPlan.Warnings.AddRemedyDetails(func(remedy errdefs.Remedy) string {
			return command.ExplainWarning(remedy, opts.stack)
		})
		return opts.output.PrintResult(nemoCli, upPlan, upPlan.String())
	}

	if err := command.MoveHomeRecords(ctx, nemoEngine, stack, "up", progressPrinter); err != nil {
		return err
	}
	upResult, err := nemoEngine.Up(ctx, stack, engineOptions)
	if err != nil {
		return err
	}
	return opts.output.PrintJSONResult(nemoCli, upResult)
}
