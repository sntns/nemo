package installation

import (
	"cmp"
	"fmt"
	"io"
	"maps"
	"slices"
	"time"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/cli/command"
	"github.com/sntns/nemo/cli/command/formatter"
	"github.com/sntns/nemo/pkg/nemo"
)

func newShowCommand(nemoCli command.Cli) *cobra.Command {
	return newReadCommand(nemoCli, "show INSTALLATION", "Show an installation: its bundle, target, parameters and credential sources", cobra.ExactArgs(1),
		func(api *nemo.Nemo, cmd *cobra.Command, stack string, arguments []string) (any, func(io.Writer), error) {
			installation, err := api.Installation(cmd.Context(), stack, arguments[0])
			return installation, func(output io.Writer) {
				status := installation.Status
				fmt.Fprintf(output, "Name:\t%s\n", installation.Name)
				fmt.Fprintf(output, "Stack:\t%s\n", installation.Stack)
				fmt.Fprintf(output, "Bundle:\t%s %s\n", cmp.Or(status.BundleReference, installation.Bundle.File, installation.Bundle.Repository), status.BundleVersion)
				fmt.Fprintf(output, "Target:\t%s %s\n", installation.Target.Orchestrator, cmp.Or(installation.Target.Host, installation.Target.Context))
				fmt.Fprintf(output, "State:\t%s %s\n", formatter.LastAction(status.Action, status.ResultStatus), formatter.Ago(status.Modified, time.Now()))
				if len(installation.Parameters) > 0 {
					fmt.Fprintln(output, "Parameters:")
					for _, name := range slices.Sorted(maps.Keys(installation.Parameters)) {
						fmt.Fprintf(output, "  %s\t%s\n", name, installation.Parameters[name])
					}
				}
				if len(installation.Credentials) > 0 {
					fmt.Fprintln(output, "Credentials:")
					for _, credential := range installation.Credentials {
						source := credential.Source.Value
						// A value source holds the secret itself.
						if credential.Source.Key == "value" {
							source = nemo.Redacted
						}
						fmt.Fprintf(output, "  %s\t%s:%s\n", credential.Name, credential.Source.Key, source)
					}
				}
			}, err
		})
}
