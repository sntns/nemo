// Package bundle holds the commands on bundles.
package bundle

import (
	"github.com/spf13/cobra"

	"github.com/sntns/nemo/cli/command"
)

// NewBundleCommand returns the command that groups the commands on bundles.
func NewBundleCommand(nemoCli command.Cli) *cobra.Command {
	cmd := &cobra.Command{Use: "bundle", Short: "Build and copy bundles"}
	cmd.AddCommand(newBuildCommand(nemoCli), newCopyCommand(nemoCli))
	return cmd
}
