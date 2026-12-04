package installation

import (
	"fmt"
	"io"
	"time"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/cli/command"
	"github.com/sntns/nemo/cli/command/formatter"
	"github.com/sntns/nemo/pkg/nemo"
)

func newListCommand(nemoCli command.Cli) *cobra.Command {
	return newReadCommand(nemoCli, "list", "List the installations of a stack", cobra.NoArgs,
		func(api *nemo.Nemo, cmd *cobra.Command, stack string, _ []string) (any, func(io.Writer), error) {
			installations, err := api.Installations(cmd.Context(), stack)
			return installations, func(output io.Writer) {
				fmt.Fprintln(output, "NAME\tVERSION\tSTATE\tMODIFIED")
				now := time.Now()
				for _, installation := range installations {
					fmt.Fprintf(output, "%s\t%s\t%s\t%s\n", installation.Name, installation.Status.BundleVersion,
						formatter.LastAction(installation.Status.Action, installation.Status.ResultStatus), formatter.Ago(installation.Status.Modified, now))
				}
			}, err
		})
}
