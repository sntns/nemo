package installation

import (
	"fmt"
	"io"
	"maps"
	"slices"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/cli/command"
	"github.com/sntns/nemo/pkg/nemo"
)

func newOutputsCommand(nemoCli command.Cli) *cobra.Command {
	return newReadCommand(nemoCli, "outputs INSTALLATION [OUTPUT]", "List the outputs of an installation, the last value of each, or print one", cobra.RangeArgs(1, 2),
		func(api *nemo.Nemo, cmd *cobra.Command, stack string, arguments []string) (any, func(io.Writer), error) {
			runs, err := api.Runs(cmd.Context(), stack, arguments[0])
			outputs := map[string]string{}
			for _, run := range runs {
				maps.Copy(outputs, run.Outputs)
			}
			if len(arguments) == 2 {
				value, ok := outputs[arguments[1]]
				if !ok && err == nil {
					err = fmt.Errorf("installation %s has no output %s", arguments[0], arguments[1])
				}
				return value, func(io.Writer) { fmt.Fprintln(cmd.OutOrStdout(), value) }, err
			}
			return outputs, func(output io.Writer) {
				fmt.Fprintln(output, "NAME\tVALUE")
				for _, name := range slices.Sorted(maps.Keys(outputs)) {
					fmt.Fprintf(output, "%s\t%s\n", name, outputs[name])
				}
			}, err
		})
}
