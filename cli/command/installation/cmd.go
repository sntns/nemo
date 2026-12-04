// Package installation holds the commands on one installation.
package installation

import (
	"github.com/spf13/cobra"

	"github.com/sntns/nemo/cli/command"
)

// NewInstallationCommand returns the command that groups the commands on
// one installation: what nemo remembers of it, and the CNAB actions on it,
// without a stack's manifest.
func NewInstallationCommand(nemoCli command.Cli) *cobra.Command {
	cmd := &cobra.Command{Use: "installation", Short: "What nemo remembers of an installation, and the CNAB actions on one, without a manifest"}
	cmd.AddCommand(
		newListCommand(nemoCli), newShowCommand(nemoCli), newRunsCommand(nemoCli), newOutputsCommand(nemoCli),
		newInstallCommand(nemoCli), newUpgradeCommand(nemoCli), newUninstallCommand(nemoCli),
	)
	return cmd
}
