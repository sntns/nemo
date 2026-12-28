package installation

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/next/cli/command"
	"github.com/sntns/nemo/next/cli/command/completion"
	"github.com/sntns/nemo/next/cli/command/formatter"
	"github.com/sntns/nemo/next/pkg/engine"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/records"
)

type outputsOptions struct {
	name       string
	outputName string
	target     string
	stack      command.StackOptions
	output     command.OutputOptions
}

func newOutputsCommand(nemoCli *command.NemoCli) *cobra.Command {
	var opts outputsOptions

	cmd := &cobra.Command{
		Use:   "outputs INSTALLATION [OUTPUT]",
		Short: "List the outputs of an installation, or print the value of one",
		Long: `List the outputs that the bundle of an installation gave, or print the value of OUTPUT. The value is
printed as the bundle wrote it, with nothing after it except on a terminal, even if it is sensitive: it can go to a file
or to a variable. nemo reads the outputs in the records, and does not connect to the target.

In the list, the sensitive outputs are hidden, except with --format json.`,
		Example: `  nemo installation outputs database
  export DATABASE_URL="$(nemo installation outputs database url)"`,
		Args:              command.RequiresRangeArgs(1, 2),
		ValidArgsFunction: completion.OutputNames(nemoCli),
		RunE: func(cmd *cobra.Command, args []string) error {
			opts.name = args[0]
			if len(args) > 1 {
				opts.outputName = args[1]
			}
			err := runOutputs(cmd.Context(), nemoCli, opts)
			return opts.output.HandleError(nemoCli, err)
		},
	}

	flags := cmd.Flags()
	opts.stack.AddFlags(flags)
	addTargetFlag(flags, &opts.target)
	opts.output.AddFormatFlag(flags)
	flags.Lookup("format").Usage = "print the result or the error as JSON on stdout, with the value of the sensitive outputs"
	return cmd
}

// jsonOutput is an output in the JSON of the command. The list has them by name.
type jsonOutput struct {
	Value     *records.Value `json:"value,omitempty"`
	Sensitive bool           `json:"sensitive"`
	Outdated  bool           `json:"outdated,omitempty"`
}

func newJSONOutput(output engine.InstallationValue) jsonOutput {
	return jsonOutput{
		Value:     output.Value,
		Sensitive: output.Sensitive,
		Outdated:  output.Outdated,
	}
}

func runOutputs(ctx context.Context, nemoCli *command.NemoCli, opts outputsOptions) error {
	installationInfo, err := findInstallation(ctx, nemoCli, opts.stack, opts.name, opts.target)
	if err != nil {
		return err
	}
	if opts.outputName == "" {
		jsonOutputs := map[string]jsonOutput{}
		for _, output := range installationInfo.Outputs {
			jsonOutputs[output.Name] = newJSONOutput(output)
		}
		return opts.output.PrintResult(nemoCli, jsonOutputs, formatValues("OUTPUT", installationInfo.Outputs))
	}

	index := slices.IndexFunc(installationInfo.Outputs, func(output engine.InstallationValue) bool {
		return output.Name == opts.outputName
	})
	if index < 0 && len(installationInfo.Outputs) == 0 {
		return errdefs.Errorf(errdefs.ErrNotFound, "installation %s has no output", opts.name)
	}
	if index < 0 {
		outputNames := []string{}
		for _, output := range installationInfo.Outputs {
			outputNames = append(outputNames, output.Name)
		}
		return errdefs.Errorf(errdefs.ErrNotFound, "installation %s has no output %s: its outputs are %s", opts.name, opts.outputName, strings.Join(outputNames, ", "))
	}
	output := installationInfo.Outputs[index]
	if output.Value == nil {
		return errdefs.Errorf(errdefs.ErrNotFound, "the value of output %s was lost: the next run of %s gives it again", output.Name, opts.name)
	}
	if output.Outdated {
		_, _ = fmt.Fprintf(nemoCli.Err(), "warning: output %s may be outdated: the last run of %s may have changed it, but its new value was lost\n", output.Name, opts.name)
	}
	if opts.output.Format == command.FormatJSON {
		return opts.output.PrintJSONResult(nemoCli, newJSONOutput(output))
	}
	_, err = io.WriteString(nemoCli.Out(), string(*output.Value))
	if err != nil {
		return err
	}
	if formatter.IsTerminal(nemoCli.Out()) {
		_, err = io.WriteString(nemoCli.Out(), "\n") // the prompt of the shell comes next
	}
	return err
}
