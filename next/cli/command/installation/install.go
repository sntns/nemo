package installation

import (
	"context"
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/next/cli/command"
	"github.com/sntns/nemo/next/pkg/engine"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/plan"
)

type installOptions struct {
	name   string
	stack  command.StackOptions
	bundle bundleOptions
	inputs command.InputOptions
	lock   command.LockOptions
	output command.OutputOptions

	// The target of a stack that the command creates.
	orchestrator  string
	host          string
	dockerContext string
}

func newInstallCommand(nemoCli *command.NemoCli) *cobra.Command {
	var opts installOptions

	cmd := &cobra.Command{
		Use:   "install INSTALLATION",
		Short: "Install a bundle in a stack, under the name INSTALLATION",
		Long: `Install a bundle in a stack, under the name INSTALLATION. The bundle, the parameters and the sources
of the credentials are saved in the manifest of the stack, unless the manifest is a file given
with -f: nemo never modifies this file.

With --orchestrator, the command creates the stack if it does not exist. A stack on Kubernetes
uses the current context of the kubeconfig. For another context, write a manifest that has
target.kubernetes.context.`,
		Example: `  nemo installation install cache --bundle docker://registry.example.com/shop/cache:1.0.0 --stack shop
  nemo installation install cache --bundle oci:build/cache.oci --stack tools --orchestrator compose`,
		Args: command.ExactArgs(1),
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
	flags.StringVar(&opts.orchestrator, "orchestrator", "", "create the stack if it does not exist, with this `ORCHESTRATOR`: compose, swarm or kubernetes")
	flags.StringVar(&opts.host, "host", "", "the `ADDRESS` of the Docker engine of a stack to create, such as ssh://user@server (default: the one of the current docker context)")
	flags.StringVar(&opts.dockerContext, "context", "", "the docker `CONTEXT` of a stack to create")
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
	progressPrinter := opts.output.NewProgressPrinter(nemoCli)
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
		// These options create a stack. After a failure, the same command runs again, and
		// finds the stack that it created.
		if opts.orchestrator != "" && opts.orchestrator != stack.Manifest.Target.Orchestrator {
			return engine.Stack{}, false, errdefs.Errorf(errdefs.ErrInvalid, "stack %s already exists with --orchestrator %s: --orchestrator %s is only for a new stack", stack.Manifest.Name, stack.Manifest.Target.Orchestrator, opts.orchestrator)
		}
		if opts.host != "" && opts.host != stack.Manifest.Target.Host {
			return engine.Stack{}, false, errdefs.Errorf(errdefs.ErrInvalid, "stack %s already exists with another host: --host is only for a new stack", stack.Manifest.Name)
		}
		if opts.dockerContext != "" && opts.dockerContext != stack.Manifest.Target.Context {
			return engine.Stack{}, false, errdefs.Errorf(errdefs.ErrInvalid, "stack %s already exists with another docker context: --context is only for a new stack", stack.Manifest.Name)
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

	if opts.orchestrator == "" {
		return engine.Stack{}, false, errdefs.Errorf(errdefs.ErrNotFound, "stack %s not found: to create the stack, add --orchestrator with compose, swarm or kubernetes", selectedStack.Name)
	}
	newManifest := &manifest.Manifest{
		SchemaVersion: manifest.SchemaVersion,
		Name:          selectedStack.Name,
		Target: manifest.Target{
			Orchestrator: opts.orchestrator,
			Host:         opts.host,
			Context:      opts.dockerContext,
		},
	}
	return engine.Stack{Manifest: newManifest}, true, nil
}
