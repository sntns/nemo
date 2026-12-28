// Package installation holds the commands that act on one installation of a
// stack, or that read its records. They save what they change in the manifest of
// the store, and never write a file given with -f.
package installation

import (
	"github.com/spf13/cobra"

	"github.com/sntns/nemo/next/cli/command"
)

// NewInstallationCommand returns the "nemo installation" command.
func NewInstallationCommand(nemoCli *command.NemoCli) *cobra.Command {
	return command.NewGroupCommand("installation", "Install, upgrade or uninstall one bundle of a stack, and see what the records have of it",
		newListCommand(nemoCli),
		newInspectCommand(nemoCli),
		newOutputsCommand(nemoCli),
		newInstallCommand(nemoCli),
		newUpgradeCommand(nemoCli),
		newUninstallCommand(nemoCli),
		newInvokeCommand(nemoCli),
		newRunsCommand(nemoCli),
	)
}
