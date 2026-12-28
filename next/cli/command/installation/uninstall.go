package installation

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/next/cli/command"
	"github.com/sntns/nemo/next/cli/command/completion"
	"github.com/sntns/nemo/next/pkg/engine"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/records"
)

type uninstallOptions struct {
	name   string
	stack  command.StackOptions
	inputs command.InputOptions
	lock   command.LockOptions
	output command.OutputOptions
}

func newUninstallCommand(nemoCli *command.NemoCli) *cobra.Command {
	var opts uninstallOptions

	cmd := &cobra.Command{
		Use:   "uninstall INSTALLATION",
		Short: "Uninstall one installation of a stack",
		Long: `Uninstall one installation of a stack, and remove it from the manifest of the stack, unless the
manifest is a file given with -f: nemo never modifies this file. The next nemo up with this file
installs it again.`,
		Args:              command.ExactArgs(1),
		ValidArgsFunction: completion.OneInstallationName(nemoCli),
		RunE: func(cmd *cobra.Command, args []string) error {
			opts.name = args[0]
			err := runUninstall(cmd.Context(), nemoCli, opts)
			return opts.output.HandleError(nemoCli, command.AddUnlockHint(err, opts.stack.File))
		},
	}

	flags := cmd.Flags()
	opts.stack.AddFlags(flags)
	opts.inputs.AddFlags(flags)
	opts.lock.AddFlags(flags)
	opts.output.AddFlags(flags)
	return cmd
}

func runUninstall(ctx context.Context, nemoCli *command.NemoCli, opts uninstallOptions) error {
	callerInputs, err := opts.inputs.ParseCallerInputs()
	if err != nil {
		return err
	}
	stack, err := nemoCli.GetStackWithManifest(ctx, opts.stack)
	if err != nil {
		return err
	}
	stackName := stack.Manifest.Name
	progressPrinter := opts.output.NewProgressPrinter(nemoCli)
	if opts.stack.File == "" {
		unlockManifest, err := nemoCli.LockManifest(ctx, stackName, "installation uninstall", opts.lock, progressPrinter)
		if err != nil {
			return err
		}
		defer unlockManifest()
		// Another command may have changed the manifest before this one took the lock.
		stack, err = nemoCli.GetStackWithManifest(ctx, command.StackOptions{Name: stackName})
		if err != nil {
			return err
		}
	}
	nemoEngine, err := nemoCli.NewEngine(opts.lock.EngineOption())
	if err != nil {
		return err
	}
	if err := command.MoveHomeRecords(ctx, nemoEngine, stack, "installation uninstall", progressPrinter); err != nil {
		return err
	}

	// Read what the records and the saved manifest have of the installation
	stack.TargetID, err = nemoEngine.GetTarget(ctx, stack)
	if err != nil {
		return err
	}
	stackRecords, recordsInfo, err := nemoEngine.GetRecords(ctx, stack)
	if err != nil {
		return err
	}
	var installation *records.Installation
	if stackRecords != nil {
		installation = stackRecords.Installations[opts.name]
	}
	isAlreadyUninstalled := installation != nil &&
		installation.LastAppliedRun.Action == records.ActionUninstall &&
		installation.PendingRun == nil &&
		!installation.IsPresent()
	_, isInManifest := stack.Manifest.FindInstallation(opts.name)
	isInSavedManifest := isInManifest && opts.stack.File == "" // a file given with -f is never written
	if isAlreadyUninstalled && !isInSavedManifest {
		return errdefs.Errorf(errdefs.ErrNotFound, "installation %s is already uninstalled", opts.name)
	}

	// Uninstall it, unless there is nothing to uninstall. notInstalledReason is then why.
	var notInstalledReason string
	var downResult *engine.Result
	switch {
	case isAlreadyUninstalled:
		notInstalledReason = "is already uninstalled"
	case installation == nil && isInSavedManifest:
		notInstalledReason = "was never installed"
	default:
		// The engine refuses an installation that is not in the records.
		downResult, err = nemoEngine.Down(ctx, stack, engine.DownOptions{
			Events:        progressPrinter,
			Installations: []string{opts.name},
			CallerInputs:  callerInputs,
		})
		if err != nil {
			return err
		}
		_, isInPlan := downResult.Plan.Node(plan.NodeID(plan.KindInstallation, opts.name))
		if !isInPlan {
			notInstalledReason = "was never installed" // its installs were canceled before they started
		}
	}
	if downResult == nil {
		downResult = &engine.Result{
			Plan: &plan.Plan{
				SchemaVersion: plan.SchemaVersion,
				Stack:         stackName,
				Request: plan.Request{
					Direction:     plan.DirectionDown,
					Policy:        plan.PolicyConverge,
					Installations: []string{opts.name},
				},
				Nodes: []plan.Node{},
			},
			Nodes:   []plan.NodeResult{},
			Records: recordsInfo,
		}
	}
	if !isInSavedManifest {
		return opts.output.PrintJSONResult(nemoCli, downResult)
	}

	// Remove it from the saved manifest, unless it is still installed on another target
	stackRecords, _, err = nemoEngine.GetRecords(ctx, stack)
	if err != nil {
		return err
	}
	if stackRecords != nil && stackRecords.Installations[opts.name].IsPresent() {
		// A nemo up of a file, which does not lock the saved manifest, installed it again.
		return opts.output.PrintJSONResult(nemoCli, downResult)
	}
	otherTargets := stackRecords.ListOtherTargetNames(opts.name)
	if len(otherTargets) > 0 {
		opts.output.PrintWarning(nemoCli, stackName, fmt.Sprintf("installation %s is still installed on %s: it stays in the saved manifest of stack %s, and the next nemo up will install it on this target again", opts.name, strings.Join(otherTargets, ", "), stackName))
		return opts.output.PrintJSONResult(nemoCli, downResult)
	}
	if notInstalledReason != "" {
		opts.output.PrintWarning(nemoCli, stackName, fmt.Sprintf("installation %s %s: it is removed from the saved manifest of stack %s", opts.name, notInstalledReason, stackName))
	}
	err = nemoCli.ManifestStore().Update(stackName, func(stackManifest *manifest.Manifest) {
		stackManifest.Installations = slices.DeleteFunc(stackManifest.Installations, func(installation manifest.Installation) bool {
			return installation.Name == opts.name
		})
	})
	if err != nil {
		return err
	}
	return opts.output.PrintJSONResult(nemoCli, downResult)
}
