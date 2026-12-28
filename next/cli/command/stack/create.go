package stack

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/next/cli/command"
	"github.com/sntns/nemo/next/cli/command/progress"
	"github.com/sntns/nemo/next/cli/command/stack/editor"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/manifest"
)

type createOptions struct {
	name string
	lock command.LockOptions
}

func newCreateCommand(nemoCli *command.NemoCli) *cobra.Command {
	var opts createOptions

	cmd := &cobra.Command{
		Use:   "create [NAME]",
		Short: "Create a stack in an editor, and make it the current stack",
		Long: `Create a stack in an editor, which asks for its bundles, its target, and the parameters and the
credentials that the bundles declare. Its manifest is saved in NEMO_HOME (by default ~/.nemo), and the
stack becomes the current one. Nothing is deployed: nemo up does it.

The editor needs a terminal. In a script, write the manifest and run nemo stack import.`,
		Example: `  nemo stack create shop
  nemo up`,
		Args: command.RequiresRangeArgs(0, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				opts.name = args[0]
			}
			return runCreate(cmd.Context(), nemoCli, opts)
		},
	}

	opts.lock.AddFlags(cmd.Flags())
	return cmd
}

func runCreate(ctx context.Context, nemoCli *command.NemoCli, opts createOptions) error {
	if !canOpenEditor(nemoCli) {
		return errdefs.Errorf(errdefs.ErrInvalid, "nemo stack create opens an editor, which needs a terminal: without one, write the manifest, then run nemo stack import FILE")
	}
	if opts.name != "" {
		if err := manifest.ValidateStackName(opts.name); err != nil {
			return err
		}
		if err := checkStackIsNew(nemoCli, opts.name); err != nil {
			return err
		}
	}

	newManifest := &manifest.Manifest{
		SchemaVersion: manifest.SchemaVersion,
		Name:          opts.name,
	}
	if err := openEditor(ctx, nemoCli, newManifest, editor.ModeCreate); err != nil {
		return fmt.Errorf("the stack was not created: %w", err)
	}

	unlockManifest, err := nemoCli.LockManifest(ctx, newManifest.Name, "stack create", opts.lock, progress.NewTextPrinter(nemoCli.Err()))
	if err != nil {
		return err
	}
	defer unlockManifest()
	// Another command may have created it while the editor was open.
	if err := checkStackIsNew(nemoCli, newManifest.Name); err != nil {
		return err
	}
	manifestStore := nemoCli.ManifestStore()
	if err := manifestStore.Save(newManifest); err != nil {
		return err
	}
	if err := manifestStore.SetCurrent(newManifest.Name); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(nemoCli.Err(), "Created stack %s, which is now the current stack. To deploy it, run nemo up\n", newManifest.Name)
	return nil
}

func checkStackIsNew(nemoCli *command.NemoCli, stackName string) error {
	if isStackSaved(nemoCli, stackName) {
		return errdefs.Errorf(errdefs.ErrConflict, "stack %s already exists: to change it, run nemo stack edit %s", stackName, stackName)
	}
	return nil
}
