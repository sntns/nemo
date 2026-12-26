// Package bundle holds the commands that act on bundles, without a stack.
package bundle

import (
	"github.com/spf13/cobra"

	"github.com/sntns/nemo/next/cli/command"
)

// NewBundleCommand returns the "nemo bundle" command.
func NewBundleCommand(nemoCli *command.NemoCli) *cobra.Command {
	return command.NewGroupCommand("bundle", "Build, copy and inspect bundles",
		newBuildCommand(nemoCli),
		newCopyCommand(nemoCli),
		newInspectCommand(nemoCli),
	)
}
