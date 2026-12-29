package installation

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/cli/command"
	"github.com/sntns/nemo/cli/command/completion"
	"github.com/sntns/nemo/pkg/engine"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/plan"
)

type upgradeOptions struct {
	name   string
	stack  command.StackOptions
	bundle bundleOptions
	inputs command.InputOptions
	lock   command.LockOptions
	output command.OutputOptions
}

func newUpgradeCommand(nemoCli *command.NemoCli) *cobra.Command {
	var opts upgradeOptions

	cmd := &cobra.Command{
		Use:   "upgrade INSTALLATION",
		Short: "Upgrade one installation of a stack, or change its parameters",
		Long: `Upgrade one installation of a stack, with another version of its bundle or with other parameters. They
are saved in the manifest of the stack once the upgrade has succeeded, unless the manifest is a
file given with -f: nemo never modifies this file.`,
		Example:           `  nemo installation upgrade api --version 1.5.0 --param log-level=debug`,
		Args:              command.ExactArgs(1),
		ValidArgsFunction: completion.OneInstallationName(nemoCli),
		RunE: func(cmd *cobra.Command, args []string) error {
			opts.name = args[0]
			err := runUpgrade(cmd.Context(), nemoCli, opts)
			return opts.output.HandleError(nemoCli, command.AddUnlockHint(err, opts.stack.File))
		},
	}

	flags := cmd.Flags()
	opts.stack.AddFlags(flags)
	opts.inputs.AddFlags(flags)
	opts.bundle.AddFlags(flags)
	opts.lock.AddFlags(flags)
	opts.output.AddFlags(flags)
	return cmd
}

func runUpgrade(ctx context.Context, nemoCli *command.NemoCli, opts upgradeOptions) error {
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

	stack, err := nemoCli.GetStackWithManifest(ctx, opts.stack)
	if err != nil {
		return err
	}
	progressPrinter := command.NewWarningExplainer(opts.output.NewProgressPrinter(nemoCli), opts.stack)
	if opts.stack.File == "" {
		unlockManifest, err := nemoCli.LockManifest(ctx, stack.Manifest.Name, "installation upgrade", opts.lock, progressPrinter)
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

	change := installationChange{
		installation: opts.name,
		bundle:       bundle,
		version:      opts.bundle.version,
		parameters:   parameters,
		credentials:  credentials,
	}
	installation, isInManifest := stack.Manifest.FindInstallation(opts.name)
	if !isInManifest {
		return errdefs.Errorf(errdefs.ErrNotFound, "stack %s has no installation %s: to add one, run nemo installation install %s --bundle BUNDLE%s", stack.Manifest.Name, opts.name, opts.name, opts.stack.FormatFlags())
	}
	if opts.bundle.version != "" && opts.bundle.address == "" && installation.Bundle.File != "" {
		return errdefs.Errorf(errdefs.ErrInvalid, "--version cannot be used for installation %s: its bundle is %s, which has its own version. Give another bundle with --bundle", opts.name, installation.Bundle.File)
	}
	change.Apply(stack.Manifest)

	nemoEngine, err := nemoCli.NewEngine(opts.lock.EngineOption())
	if err != nil {
		return err
	}
	if err := command.MoveHomeRecords(ctx, nemoEngine, stack, "installation upgrade", progressPrinter); err != nil {
		return err
	}
	engineOptions := engine.UpOptions{
		Events:        progressPrinter,
		Installations: []string{opts.name},
		Policy:        plan.PolicyConverge,
	}
	upResult, err := nemoEngine.Up(ctx, stack, engineOptions)
	if err != nil {
		return err
	}

	// Save the manifest last, unlike an install: an upgrade that fails or is
	// killed leaves it as it was, and the next nemo up goes back to it. A file
	// given with -f is never written.
	if opts.stack.File == "" {
		if err := nemoCli.ManifestStore().Update(stack.Manifest.Name, change.Apply); err != nil {
			return err
		}
	}
	return opts.output.PrintJSONResult(nemoCli, upResult)
}
