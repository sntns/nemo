// Package stack holds the commands on stacks: those that keep their
// manifests, and those that bring them up, down, and show where they stand.
package stack

import (
	"github.com/spf13/cobra"

	"github.com/sntns/nemo/cli/command"
)

// NewStackCommand returns the command that groups the commands on the
// stacks nemo keeps.
func NewStackCommand(nemoCli command.Cli) *cobra.Command {
	cmd := &cobra.Command{Use: "stack", Short: "Keep stacks: their manifests, in nemo's home, and the current one"}
	cmd.AddCommand(
		newCreateCommand(nemoCli), newEditCommand(nemoCli), newImportCommand(nemoCli), newUseCommand(nemoCli),
		newListCommand(nemoCli), newInspectCommand(nemoCli), newSetCommand(nemoCli), newRemoveCommand(nemoCli),
	)
	return cmd
}
