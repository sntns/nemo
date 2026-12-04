package stack

import (
	"cmp"
	"context"
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/cli/command"
	"github.com/sntns/nemo/cli/command/completion"
	"github.com/sntns/nemo/cli/command/stack/editor"
)

func newEditCommand(nemoCli command.Cli) *cobra.Command {
	return &cobra.Command{
		Use:               "edit [NAME]",
		ValidArgsFunction: completion.Stacks(nemoCli),
		Short:             "Change a stack in the editor, the current one by default",
		Long: `Open a stack in the editor, on its review: what is missing is marked, and
each line opens the step that changes it.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runEdit(cmd.Context(), nemoCli, optional(args))
		},
	}
}

func runEdit(ctx context.Context, nemoCli command.Cli, name string) error {
	if err := interactive(nemoCli, "nemo stack edit", "use nemo stack set"); err != nil {
		return err
	}
	edited, err := nemoCli.Stack("", name)
	if err != nil {
		return err
	}
	store, err := nemoCli.StackStore()
	if err != nil {
		return err
	}
	changed, saved, err := editor.Run(ctx, nemoCli, store, edited, editor.ModeEdit)
	if err != nil || !saved {
		return cmp.Or(err, errors.New("stack not changed"))
	}
	if err := store.Save(changed, ""); err != nil {
		return err
	}
	path, err := store.Path(changed.Name)
	fmt.Fprintf(nemoCli.Err(), "Stack %s written to %s\n", changed.Name, path)
	return err
}
