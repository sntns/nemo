package stack

import (
	"context"
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/next/cli/command"
	"github.com/sntns/nemo/next/cli/command/completion"
	"github.com/sntns/nemo/next/cli/command/progress"
	"github.com/sntns/nemo/next/cli/command/stack/editor"
	"github.com/sntns/nemo/next/pkg/errdefs"
)

type editOptions struct {
	name string
	lock command.LockOptions
}

func newEditCommand(nemoCli *command.NemoCli) *cobra.Command {
	var opts editOptions

	cmd := &cobra.Command{
		Use:   "edit [NAME]",
		Short: "Change the saved manifest of a stack in an editor, by default the current one",
		Long: `Change the saved manifest of a stack in an editor, by default the current one. The editor shows the
stack and what it lacks, and each line opens the question that changes it. Nothing is deployed: nemo up
does it. While the editor is open, the other commands that change or deploy this stack wait.

The editor needs a terminal. In a script, use nemo stack set.`,
		Example: `  nemo stack edit
  nemo stack edit shop`,
		Args:              command.RequiresRangeArgs(0, 1),
		ValidArgsFunction: completion.StackNames(nemoCli),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				opts.name = args[0]
			}
			return runEdit(cmd.Context(), nemoCli, opts)
		},
	}

	opts.lock.AddFlags(cmd.Flags())
	return cmd
}

func runEdit(ctx context.Context, nemoCli *command.NemoCli, opts editOptions) error {
	if !canOpenEditor(nemoCli) {
		return errdefs.Errorf(errdefs.ErrInvalid, "nemo stack edit opens an editor, which needs a terminal: without one, run nemo stack set, or change the manifest and run nemo stack import FILE")
	}
	manifestStore := nemoCli.ManifestStore()
	stackName := opts.name
	if stackName == "" {
		currentStackName, err := manifestStore.GetCurrent()
		if err != nil {
			return err
		}
		if currentStackName == "" {
			return errdefs.Errorf(errdefs.ErrInvalid, "no current stack: run nemo stack edit NAME, or create a stack with nemo stack create")
		}
		stackName = currentStackName
	}
	// The editor also opens a manifest that is not valid, to correct it.
	if _, err := manifestStore.LoadWithoutValidation(stackName); err != nil {
		if errors.Is(err, errdefs.ErrNotFound) {
			_, err = nemoCli.GetStackWithManifest(ctx, command.StackOptions{Name: stackName})
		}
		return err
	}
	unlockManifest, err := nemoCli.LockManifest(ctx, stackName, "stack edit", opts.lock, progress.NewTextPrinter(nemoCli.Err()))
	if err != nil {
		return err
	}
	defer unlockManifest()

	// Read the manifest again: another command may have changed it before the lock.
	stackManifest, err := manifestStore.LoadWithoutValidation(stackName)
	if err != nil {
		return err
	}
	if err := openEditor(ctx, nemoCli, stackManifest, editor.ModeEdit); err != nil {
		return fmt.Errorf("stack %s was not changed: %w", stackName, err)
	}
	if err := manifestStore.Save(stackManifest); err != nil {
		return err
	}
	stackFlags := command.StackOptions{Name: opts.name}.FormatFlags()
	_, _ = fmt.Fprintf(nemoCli.Err(), "Changed the manifest of stack %s. To apply it, run nemo up%s\n", stackName, stackFlags)
	return nil
}
