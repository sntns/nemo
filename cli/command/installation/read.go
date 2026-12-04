package installation

import (
	"io"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/cli/command"
	"github.com/sntns/nemo/cli/command/completion"
	"github.com/sntns/nemo/cli/command/formatter"
	"github.com/sntns/nemo/pkg/nemo"
)

// newReadCommand is a command that reads what nemo keeps of the
// installations of a stack, --stack else the current one, and prints it
// as text, or as JSON with --json.
func newReadCommand(nemoCli command.Cli, use, short string, arguments cobra.PositionalArgs, read func(api *nemo.Nemo, cmd *cobra.Command, stack string, arguments []string) (any, func(io.Writer), error)) *cobra.Command {
	cmd := &cobra.Command{
		Use:               use,
		Short:             short,
		Args:              arguments,
		ValidArgsFunction: completion.Installations(nemoCli),
		RunE: func(cmd *cobra.Command, arguments []string) error {
			stack, err := nemoCli.StackName("")
			if err != nil {
				return err
			}
			api, err := nemoCli.API(nemo.Options{})
			if err != nil {
				return err
			}
			record, text, err := read(api, cmd, stack, arguments)
			if err != nil {
				return err
			}
			if asJSON, _ := cmd.Flags().GetBool("json"); asJSON {
				return formatter.Render(cmd, record, nil)
			}
			table := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 3, ' ', 0)
			text(table)
			return table.Flush()
		},
	}
	cmd.Flags().Bool("json", false, "print it as JSON on stdout")
	return cmd
}
