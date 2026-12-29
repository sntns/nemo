package stack

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/cli/command"
	"github.com/sntns/nemo/cli/command/completion"
	"github.com/sntns/nemo/cli/command/progress"
	"github.com/sntns/nemo/pkg/engine"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/event"
	"github.com/sntns/nemo/pkg/manifest"
	"github.com/sntns/nemo/pkg/records"
)

type removeOptions struct {
	name    string
	target  string
	records string
	force   bool
	lock    command.LockOptions
}

func newRemoveCommand(nemoCli *command.NemoCli) *cobra.Command {
	var opts removeOptions

	cmd := &cobra.Command{
		Use:     "rm NAME",
		Aliases: []string{"remove"},
		Short:   "Remove the saved manifest and the records of a stack, without uninstalling anything",
		Long: `Remove the saved manifest of a stack, and its records for all its targets. Nothing is uninstalled:
run nemo down first, or add --force to leave what is installed. With --target, only the records of
this target are removed, and the manifest stays saved. This is for a target that no longer exists.
With --records, only the records of that place are removed. This is for a stack that is not saved.`,
		Example: `  nemo stack rm shop
  nemo stack rm shop --target swarm:k2x9 --force
  nemo stack rm shop --target swarm:k2x9 --force --records s3://shop-deployments/records`,
		Args:              command.ExactArgs(1),
		ValidArgsFunction: completion.StackNames(nemoCli),
		RunE: func(cmd *cobra.Command, args []string) error {
			opts.name = args[0]
			err := runRemove(cmd.Context(), nemoCli, opts)
			return command.AddUnlockHint(err, "")
		},
	}

	flags := cmd.Flags()
	flags.StringVar(&opts.target, "target", "", "remove only the records of this `TARGET`, written as in nemo stack ls: swarm:k2x9")
	flags.StringVar(&opts.records, "records", "", "the `LOCATION` of the records, such as s3://BUCKET/PREFIX, if no saved manifest gives it")
	flags.BoolVar(&opts.force, "force", false, "remove the records even if the stack is installed: its services keep running, but nemo no longer manages them")
	opts.lock.AddFlags(flags)
	return cmd
}

func runRemove(ctx context.Context, nemoCli *command.NemoCli, opts removeOptions) error {
	stack, err := nemoCli.GetStack(command.StackOptions{Name: opts.name})
	if err != nil {
		return err
	}
	nemoEngine, err := nemoCli.NewEngine(opts.lock.EngineOption())
	if err != nil {
		return err
	}
	if opts.records != "" {
		stack = engine.Stack{Manifest: &manifest.Manifest{
			Name:    opts.name,
			Records: opts.records,
		}}
	}
	if stack.Manifest == nil || opts.records != "" {
		stackRecords, _, err := nemoEngine.GetRecords(ctx, stack)
		if err == nil && stackRecords == nil {
			return errdefs.Errorf(errdefs.ErrNotFound, "stack %s not found: to list the stacks, run nemo stack ls", opts.name)
		}
	}

	// Lock the saved manifest, and read it again: another command may have changed it
	progressPrinter := progress.NewTextPrinter(nemoCli.Err())
	unlockManifest, err := nemoCli.LockManifest(ctx, opts.name, "stack rm", opts.lock, progressPrinter)
	if err != nil {
		return err
	}
	defer unlockManifest()
	if opts.records == "" {
		stack, err = nemoCli.GetStack(command.StackOptions{Name: opts.name})
		if err != nil {
			return err
		}
	}

	// Find the records. They are in the place that the manifest gives. The home still has
	// those of the targets where no command ran since the manifest gives this place.
	places := []engine.Stack{stack}
	if stack.Manifest != nil && stack.Manifest.Records != "" && opts.records == "" {
		places = append(places, engine.Stack{Name: opts.name})
	}
	recordedStacks := []engine.Stack{}
	targetIDs := []records.TargetID{}
	targetIDsByPlace := [][]records.TargetID{}
	for _, place := range places {
		stackRecords, _, err := nemoEngine.GetRecords(ctx, place)
		// --force also removes records that cannot be read, but --target has to find its
		// target in them.
		if err != nil && (!opts.force || opts.target != "") {
			return err
		}
		if err == nil && stackRecords == nil {
			continue
		}
		recordedStacks = append(recordedStacks, place)
		targetIDs = append(targetIDs, stackRecords.ListTargets()...)
		targetIDsByPlace = append(targetIDsByPlace, stackRecords.ListTargets())
	}

	// With --target, keep only the places that have records of this target
	if opts.target != "" {
		slices.SortFunc(targetIDs, func(a, b records.TargetID) int { return cmp.Compare(a.String(), b.String()) })
		targetID, err := records.FindTarget(opts.name, slices.Compact(targetIDs), opts.target)
		if err != nil {
			return fmt.Errorf("%w\n  To list the targets: nemo stack ls", err)
		}
		stacksWithTarget := []engine.Stack{}
		for i, recordedStack := range recordedStacks {
			if slices.Contains(targetIDsByPlace[i], targetID) {
				recordedStack.TargetID = targetID
				stacksWithTarget = append(stacksWithTarget, recordedStack)
			}
		}
		recordedStacks = stacksWithTarget
	}

	// Check every place before the first removal
	for _, recordedStack := range recordedStacks {
		err := nemoEngine.RemoveRecords(ctx, recordedStack, engine.RemoveRecordsOptions{
			Events: event.Discard,
			Force:  opts.force,
			DryRun: true,
		})
		if errors.Is(err, errdefs.ErrPrecondition) {
			downCommand := "nemo down -f FILE"
			if stack.Manifest != nil && opts.records == "" {
				downCommand = "nemo down --stack " + opts.name
			}
			removeCommand := "nemo stack rm " + opts.name
			if opts.target != "" {
				removeCommand += " --target " + opts.target
			}
			if opts.records != "" {
				removeCommand += " --records " + opts.records
			}
			return fmt.Errorf("%w\n  Uninstall the stack first: %s\n  To remove the records without uninstalling anything: %s --force", err, downCommand, removeCommand)
		}
		if err != nil {
			return err
		}
	}

	// Remove the records, and then the manifest, which says where they are
	for _, recordedStack := range recordedStacks {
		err := nemoEngine.RemoveRecords(ctx, recordedStack, engine.RemoveRecordsOptions{
			Events: progressPrinter,
			Force:  opts.force,
		})
		if err != nil {
			return err
		}
	}
	if opts.target != "" || opts.records != "" {
		return nil
	}
	return nemoCli.ManifestStore().Remove(opts.name)
}
