package installation

import (
	"cmp"
	"fmt"
	"io"
	"time"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/cli/command"
	"github.com/sntns/nemo/pkg/nemo"
)

func newRunsCommand(nemoCli command.Cli) *cobra.Command {
	return newReadCommand(nemoCli, "runs INSTALLATION", "List the actions run on an installation, oldest first", cobra.ExactArgs(1),
		func(api *nemo.Nemo, cmd *cobra.Command, stack string, arguments []string) (any, func(io.Writer), error) {
			runs, err := api.Runs(cmd.Context(), stack, arguments[0])
			return runs, func(output io.Writer) {
				fmt.Fprintln(output, "STARTED\tACTION\tVERSION\tSTATUS\tDURATION")
				for _, run := range runs {
					duration := ""
					if !run.Ended.IsZero() {
						duration = run.Ended.Sub(run.Started).Round(100 * time.Millisecond).String()
					}
					fmt.Fprintf(output, "%s\t%s\t%s\t%s\t%s\n", run.Started.Local().Format(time.DateTime), run.Action, run.Bundle.Version, cmp.Or(run.Status, "unknown"), duration)
				}
			}, err
		})
}
