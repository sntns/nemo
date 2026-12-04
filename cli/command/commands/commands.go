// Package commands adds nemo's commands to its root command.
package commands

import (
	"github.com/spf13/cobra"

	"github.com/sntns/nemo/cli/command"
	"github.com/sntns/nemo/cli/command/bundle"
	"github.com/sntns/nemo/cli/command/installation"
	"github.com/sntns/nemo/cli/command/stack"
)

// AddCommands adds nemo's commands to cmd, in their groups.
func AddCommands(cmd *cobra.Command, nemoCli command.Cli) {
	cmd.AddGroup(
		&cobra.Group{ID: "stacks", Title: "Stacks:"},
		&cobra.Group{ID: "installations", Title: "Installations:"},
		&cobra.Group{ID: "bundles", Title: "Bundles:"},
	)
	cobra.EnableCommandSorting = false
	for _, group := range []struct {
		id       string
		commands []*cobra.Command
	}{
		{"stacks", []*cobra.Command{
			stack.NewUpCommand(nemoCli), stack.NewDownCommand(nemoCli), stack.NewStatusCommand(nemoCli),
			stack.NewLogsCommand(nemoCli), stack.NewStackCommand(nemoCli),
		}},
		{"installations", []*cobra.Command{installation.NewInstallationCommand(nemoCli)}},
		{"bundles", []*cobra.Command{bundle.NewBundleCommand(nemoCli)}},
	} {
		for _, child := range group.commands {
			child.GroupID = group.id
			cmd.AddCommand(child)
		}
	}
}
