package installation

import (
	"context"
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/cli/command"
	"github.com/sntns/nemo/cli/command/completion"
	"github.com/sntns/nemo/pkg/engine"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/manifest"
	"github.com/sntns/nemo/pkg/plan"
)

type installOptions struct {
	name   string
	stack  command.StackOptions
	bundle bundleOptions
	inputs command.InputOptions
	lock   command.LockOptions
	output command.OutputOptions
	// newStack is for a stack that the command creates.
	newStack newStackOptions
}

func newInstallCommand(nemoCli *command.NemoCli) *cobra.Command {
	var opts installOptions

	cmd := &cobra.Command{
		Use:   "install INSTALLATION",
		Short: "Install a bundle in a stack, under the name INSTALLATION",
		Long: `Install a bundle in a stack, under the name INSTALLATION. The bundle, the parameters and the sources
of the credentials are saved in the manifest of the stack, unless the manifest is a file given
with -f: nemo never modifies this file.

With --orchestrator, the command creates the stack if it does not exist. The flags on its target and
on its installers are only for this. To change them later, change the manifest of the stack.`,
		Example: `  nemo installation install cache --bundle docker://registry.example.com/shop/cache:1.0.0 --stack shop
  nemo installation install cache --bundle oci:build/cache.oci --stack tools --orchestrator compose`,
		Args:              command.ExactArgs(1),
		ValidArgsFunction: completion.OneInstallationName(nemoCli),
		RunE: func(cmd *cobra.Command, args []string) error {
			opts.name = args[0]
			err := runInstall(cmd.Context(), nemoCli, opts)
			return opts.output.HandleError(nemoCli, command.AddUnlockHint(err, opts.stack.File))
		},
	}

	flags := cmd.Flags()
	opts.stack.AddFlags(flags)
	opts.inputs.AddFlags(flags)
	opts.bundle.AddFlags(flags)
	opts.lock.AddFlags(flags)
	opts.output.AddFlags(flags)
	opts.newStack.AddFlags(flags)
	return cmd
}

func runInstall(ctx context.Context, nemoCli *command.NemoCli, opts installOptions) error {
	parameters, err := opts.inputs.ParseParameters()
	if err != nil {
		return err
	}
	credentials, err := opts.inputs.ParseCredentials()
	if err != nil {
		return err
	}
	bundle, err := opts.bundle.ParseReference()
	if err != nil {
		return err
	}

	stack, isNewStack, err := findStackToInstallIn(ctx, nemoCli, opts.stack, opts)
	if err != nil {
		return err
	}
	progressPrinter := command.NewWarningExplainer(opts.output.NewProgressPrinter(nemoCli), opts.stack)
	if opts.stack.File == "" {
		unlockManifest, err := nemoCli.LockManifest(ctx, stack.Manifest.Name, "installation install", opts.lock, progressPrinter)
		if err != nil {
			return err
		}
		defer unlockManifest()
		// Another command may have created the stack, or changed its manifest, before this
		// one took the lock.
		stack, isNewStack, err = findStackToInstallIn(ctx, nemoCli, command.StackOptions{Name: stack.Manifest.Name}, opts)
		if err != nil {
			return err
		}
	}

	change := installationChange{
		installation: opts.name,
		bundle:       bundle,
		version:      opts.bundle.version,
		parameters:   parameters,
		credentials:  credentials,
	}
	installation, isInManifest := stack.Manifest.FindInstallation(opts.name)
	if opts.bundle.version != "" && opts.bundle.address == "" && installation.Bundle.File != "" {
		return errdefs.Errorf(errdefs.ErrInvalid, "--version cannot be used for installation %s: its bundle is %s, which has its own version. Give another bundle with --bundle", opts.name, installation.Bundle.File)
	}
	if !isInManifest && opts.stack.File != "" {
		opts.output.PrintWarning(nemoCli, stack.Manifest.Name, fmt.Sprintf("installation %s is not in %s: the next nemo up with this file will uninstall it", opts.name, stack.Manifest.File))
	}
	change.Apply(stack.Manifest)

	nemoEngine, err := nemoCli.NewEngine(opts.lock.EngineOption())
	if err != nil {
		return err
	}
	if err := command.MoveHomeRecords(ctx, nemoEngine, stack, "installation install", progressPrinter); err != nil {
		return err
	}
	engineOptions := engine.UpOptions{
		Events:        progressPrinter,
		Installations: []string{opts.name},
		Policy:        plan.PolicyConverge,
	}

	// A file given with -f is never written.
	if opts.stack.File != "" {
		upResult, err := nemoEngine.Up(ctx, stack, engineOptions)
		if err != nil {
			return err
		}
		return opts.output.PrintJSONResult(nemoCli, upResult)
	}

	// Save the manifest first: if this command is killed, the next nemo up
	// finishes the installation. A refused plan saves nothing.
	if _, err := nemoEngine.PlanUp(ctx, stack, engineOptions); err != nil {
		return err
	}
	manifestStore := nemoCli.ManifestStore()
	previousCurrentStack, err := manifestStore.GetCurrent()
	if err != nil {
		return err
	}
	var previousManifest *manifest.Manifest
	if isNewStack {
		if err := manifestStore.Save(stack.Manifest); err != nil {
			return err
		}
		if err := manifestStore.SetCurrent(stack.Manifest.Name); err != nil {
			return err
		}
	} else {
		previousManifest, err = manifestStore.Load(stack.Manifest.Name)
		if err != nil {
			return err
		}
		if err := manifestStore.Update(stack.Manifest.Name, change.Apply); err != nil {
			return err
		}
	}

	upResult, installError := nemoEngine.Up(ctx, stack, engineOptions)
	if installError == nil {
		return opts.output.PrintJSONResult(nemoCli, upResult)
	}
	if upResult != nil {
		if !isInManifest {
			opts.output.PrintWarning(nemoCli, stack.Manifest.Name, fmt.Sprintf("installation %s is saved in the manifest of stack %s: the next nemo up will install it again. To give it up, run nemo installation uninstall %s%s", opts.name, stack.Manifest.Name, opts.name, opts.stack.FormatFlags()))
		}
		return installError
	}

	// Nothing was started: put the saved manifest back as it was
	if !isNewStack {
		if err := manifestStore.Save(previousManifest); err != nil {
			return fmt.Errorf("%w\n  The manifest of stack %s could not be put back as it was: %v", installError, stack.Manifest.Name, err)
		}
		return installError
	}
	if err := manifestStore.Remove(stack.Manifest.Name); err != nil {
		return fmt.Errorf("%w\n  The manifest of stack %s could not be removed: %v", installError, stack.Manifest.Name, err)
	}
	if previousCurrentStack != "" {
		if err := manifestStore.SetCurrent(previousCurrentStack); err != nil {
			return fmt.Errorf("%w\n  The current stack could not be set to %s again: %v", installError, previousCurrentStack, err)
		}
	}
	return installError
}

// findStackToInstallIn returns the selected stack. If no stack has this name and the
// command has --orchestrator, it returns a new stack, which is not saved.
func findStackToInstallIn(ctx context.Context, nemoCli *command.NemoCli, selectedStack command.StackOptions, opts installOptions) (_ engine.Stack, isNewStack bool, err error) {
	stack, err := nemoCli.GetStackWithManifest(ctx, selectedStack)
	if err == nil {
		if err := opts.newStack.CheckExistingStack(stack.Manifest); err != nil {
			return engine.Stack{}, false, err
		}
		return stack, false, nil
	}
	if !errors.Is(err, errdefs.ErrNotFound) {
		return engine.Stack{}, false, err
	}

	// A stack that was run from a file has records and no saved manifest: a manifest with
	// this installation alone would make the next nemo up uninstall the others.
	nemoEngine, engineError := nemoCli.NewEngine()
	if engineError != nil {
		return engine.Stack{}, false, engineError
	}
	stackRecords, _, recordsError := nemoEngine.GetRecords(ctx, engine.Stack{Name: selectedStack.Name})
	if recordsError != nil {
		return engine.Stack{}, false, recordsError
	}
	if stackRecords != nil {
		return engine.Stack{}, false, err
	}

	if opts.newStack.orchestrator == "" {
		return engine.Stack{}, false, errdefs.Errorf(errdefs.ErrNotFound, "stack %s not found: to create the stack, add --orchestrator with compose, swarm or kubernetes", selectedStack.Name)
	}
	newManifest, err := opts.newStack.NewManifest(selectedStack.Name)
	if err != nil {
		return engine.Stack{}, false, err
	}
	return engine.Stack{Manifest: newManifest}, true, nil
}
