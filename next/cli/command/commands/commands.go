// Package commands puts the commands of nemo together.
package commands

import (
	"github.com/spf13/cobra"

	"github.com/sntns/nemo/next/cli/command"
	"github.com/sntns/nemo/next/cli/command/bundle"
	"github.com/sntns/nemo/next/cli/command/installation"
	"github.com/sntns/nemo/next/cli/command/stack"
)

// AddCommands adds all the commands of nemo to its root command.
func AddCommands(cmd *cobra.Command, nemoCli *command.NemoCli) {
	cmd.AddCommand(
		stack.NewUpCommand(nemoCli),
		stack.NewDownCommand(nemoCli),
		stack.NewStatusCommand(nemoCli),
		stack.NewLogsCommand(nemoCli),
		stack.NewStackCommand(nemoCli),
		installation.NewInstallationCommand(nemoCli),
		bundle.NewBundleCommand(nemoCli),
	)
}
