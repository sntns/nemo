// Package stack holds the commands that act on a whole stack.
package stack

import (
	"github.com/spf13/cobra"

	"github.com/sntns/nemo/next/cli/command"
)

// NewStackCommand returns the "nemo stack" command.
func NewStackCommand(nemoCli *command.NemoCli) *cobra.Command {
	return command.NewGroupCommand("stack", "Manage the saved stacks, their records and their locks",
		newCreateCommand(nemoCli),
		newEditCommand(nemoCli),
		newImportCommand(nemoCli),
		newUseCommand(nemoCli),
		newInspectCommand(nemoCli),
		newSetCommand(nemoCli),
		newListCommand(nemoCli),
		newRemoveCommand(nemoCli),
		newUnlockCommand(nemoCli),
	)
}
