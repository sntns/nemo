package installation

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/next/cli/command"
	"github.com/sntns/nemo/next/cli/command/completion"
	"github.com/sntns/nemo/next/pkg/engine"
)

type inspectOptions struct {
	name   string
	target string
	stack  command.StackOptions
	output command.OutputOptions
}

func newInspectCommand(nemoCli *command.NemoCli) *cobra.Command {
	var opts inspectOptions

	cmd := &cobra.Command{
		Use:   "inspect INSTALLATION",
		Short: "Show what the records have of an installation: its bundle, parameters, credentials and outputs",
		Long: `Show what the records have of an installation: its bundle, its target, its last run, and its
parameters, credentials, dependencies and outputs. nemo does not connect to the target.

The records never have the value of a credential or of a sensitive parameter. The sensitive outputs
are hidden, except with --format json, for a program that needs them.`,
		Example: `  nemo installation inspect api
  nemo installation inspect api -f shop.yaml --format json`,
		Args:              command.ExactArgs(1),
		ValidArgsFunction: completion.OneInstallationName(nemoCli),
		RunE: func(cmd *cobra.Command, args []string) error {
			opts.name = args[0]
			err := runInspect(cmd.Context(), nemoCli, opts)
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

func runInspect(ctx context.Context, nemoCli *command.NemoCli, opts inspectOptions) error {
	installationInfo, err := findInstallation(ctx, nemoCli, opts.stack, opts.name, opts.target)
	if err != nil {
		return err
	}
	return opts.output.PrintResult(nemoCli, installationInfo, formatInstallationInfo(installationInfo))
}

// formatInstallationInfo returns the description of an installation, then a table for each
// kind of thing that it has.
func formatInstallationInfo(installationInfo engine.InstallationInfo) string {
	rows := [][]string{
		{"Name:", installationInfo.Name},
		{"Bundle:", formatBundleAddress(installationInfo.Bundle)},
		{"Version:", formatVersion(installationInfo.Bundle, installationInfo.LastRun)},
	}
	if installationInfo.Bundle.Digest != "" {
		rows = append(rows, []string{"Digest:", installationInfo.Bundle.Digest})
	}
	rows = append(rows,
		[]string{"Target:", command.FormatTarget(installationInfo.Target)},
		[]string{"Last run:", formatLastRun(installationInfo.LastRun) + ", " + formatRunTime(installationInfo.LastRun)},
	)
	if installationInfo.LastRun.Message != "" {
		rows = append(rows, []string{"Message:", formatOnOneLine(installationInfo.LastRun.Message)})
	}
	sections := []string{command.FormatTable(rows)}

	if len(installationInfo.Parameters) > 0 {
		sections = append(sections, formatValues("PARAMETER", installationInfo.Parameters))
	}
	if len(installationInfo.Credentials) > 0 {
		rows := [][]string{{"CREDENTIAL"}}
		for _, credentialName := range installationInfo.Credentials {
			rows = append(rows, []string{credentialName})
		}
		sections = append(sections, command.FormatTable(rows))
	}
	if len(installationInfo.Dependencies) > 0 {
		rows := [][]string{{"DEPENDENCY", "INSTALLATION"}}
		for _, alias := range slices.Sorted(maps.Keys(installationInfo.Dependencies)) {
			rows = append(rows, []string{alias, installationInfo.Dependencies[alias]})
		}
		sections = append(sections, command.FormatTable(rows))
	}
	if len(installationInfo.Outputs) > 0 {
		sections = append(sections, formatValues("OUTPUT", installationInfo.Outputs))
	}
	return strings.Join(sections, "\n")
}

// formatValues returns the table of the parameters or of the outputs.
func formatValues(nameHeader string, values []engine.InstallationValue) string {
	rows := [][]string{{nameHeader, "VALUE"}}
	for _, value := range values {
		displayedValue := formatOnOneLine(value.DisplayedValue)
		if value.Outdated {
			displayedValue += " (outdated: the last run may have changed it)"
		}
		rows = append(rows, []string{value.Name, displayedValue})
	}
	return command.FormatTable(rows)
}

// formatOnOneLine puts a value on one line, because it may be a file.
func formatOnOneLine(text string) string {
	return strings.Join(strings.Fields(text), " ")
}
