// Package commands puts the commands of nemo together.
package commands

import (
	"github.com/spf13/cobra"

	"github.com/sntns/nemo/next/cli/command"
	"github.com/sntns/nemo/next/cli/command/bundle"
	"github.com/sntns/nemo/next/cli/command/completion"
	"github.com/sntns/nemo/next/cli/command/installation"
	"github.com/sntns/nemo/next/cli/command/stack"
)

const (
	commonGroup     = "common"
	managementGroup = "management"
)

// AddCommands adds all the commands of nemo to its root command.
func AddCommands(cmd *cobra.Command, nemoCli *command.NemoCli) {
	cmd.AddGroup(
		&cobra.Group{ID: commonGroup, Title: "Common Commands:"},
		&cobra.Group{ID: managementGroup, Title: "Management Commands:"},
	)
	addToGroup(cmd, commonGroup,
		stack.NewUpCommand(nemoCli),
		stack.NewDownCommand(nemoCli),
		stack.NewStatusCommand(nemoCli),
		stack.NewLogsCommand(nemoCli),
	)
	addToGroup(cmd, managementGroup,
		stack.NewStackCommand(nemoCli),
		installation.NewInstallationCommand(nemoCli),
		bundle.NewBundleCommand(nemoCli),
	)
	completion.RegisterFlags(cmd, nemoCli)
}

func addToGroup(cmd *cobra.Command, groupID string, subcommands ...*cobra.Command) {
	for _, subcommand := range subcommands {
		subcommand.GroupID = groupID
		cmd.AddCommand(subcommand)
	}
}
