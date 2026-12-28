package installation

import (
	"context"
	"time"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/next/cli/command"
	"github.com/sntns/nemo/next/pkg/records"
)

type listOptions struct {
	stack  command.StackOptions
	all    bool
	output command.OutputOptions
}

func newListCommand(nemoCli *command.NemoCli) *cobra.Command {
	var opts listOptions

	cmd := &cobra.Command{
		Use:     "ls",
		Aliases: []string{"list"},
		Short:   "List the installations of a stack, as its records have them",
		Long: `List the installations of a stack on all its targets, as the records have them. nemo does not
ask the targets: to know whether the services are ready, run nemo status.`,
		Args: command.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			err := runList(cmd.Context(), nemoCli, opts)
			return opts.output.HandleError(nemoCli, err)
		},
	}

	flags := cmd.Flags()
	opts.stack.AddFlags(flags)
	flags.BoolVarP(&opts.all, "all", "a", false, "also list the installations that are uninstalled")
	opts.output.AddFormatFlag(flags)
	return cmd
}

// installationSummary is an installation without its values, some of which may be secret.
type installationSummary struct {
	Name      string            `json:"name"`
	Target    records.TargetID  `json:"target,omitzero"`
	Installed bool              `json:"installed"`
	Bundle    records.BundleRef `json:"bundle,omitzero"`
	LastRun   records.Run       `json:"lastRun,omitzero"`
}

func runList(ctx context.Context, nemoCli *command.NemoCli, opts listOptions) error {
	installationInfos, _, err := listInstallations(ctx, nemoCli, opts.stack)
	if err != nil {
		return err
	}

	installationSummaries := []installationSummary{}
	targetIDs := map[records.TargetID]bool{}
	for _, installationInfo := range installationInfos {
		// An installation whose first install is running is not present yet.
		isUninstalled := !installationInfo.Present && installationInfo.LastRun.Status != records.Running
		if isUninstalled && !opts.all {
			continue
		}
		installationSummaries = append(installationSummaries, installationSummary{
			Name:      installationInfo.Name,
			Target:    installationInfo.Target,
			Installed: installationInfo.Installed,
			Bundle:    installationInfo.Bundle,
			LastRun:   installationInfo.LastRun,
		})
		targetIDs[installationInfo.Target] = true
	}

	// The target is shown only if there are several.
	header := []string{"INSTALLATION", "VERSION", "LAST RUN", "WHEN"}
	if len(targetIDs) > 1 {
		header = append(header, "TARGET")
	}
	header = append(header, "BUNDLE")
	rows := [][]string{header}
	for _, summary := range installationSummaries {
		row := []string{
			summary.Name,
			formatVersion(summary.Bundle, summary.LastRun),
			formatLastRun(summary.LastRun),
			formatRunTime(summary.LastRun),
		}
		if len(targetIDs) > 1 {
			row = append(row, command.FormatTarget(summary.Target))
		}
		row = append(row, formatBundleAddress(summary.Bundle))
		rows = append(rows, row)
	}
	return opts.output.PrintResult(nemoCli, installationSummaries, command.FormatTable(rows))
}

// formatVersion returns the version that is installed. A first install that has not ended
// only has a run.
func formatVersion(bundle records.BundleRef, lastRun records.Run) string {
	version := bundle.Version
	if version == "" {
		version = lastRun.Version
	}
	if version == "" {
		return command.EmptyCell
	}
	return version
}

func formatLastRun(run records.Run) string {
	if run.Action == "" {
		return command.EmptyCell
	}
	return run.Action + " " + command.FormatRunStatus(run.Status)
}

func formatRunTime(run records.Run) string {
	switch {
	case run.Action == "":
		return command.EmptyCell
	case run.Status == records.Running:
		return "since " + run.Created.Local().Format(time.DateTime)
	default:
		return run.Ended.Local().Format(time.DateTime)
	}
}

func formatBundleAddress(bundle records.BundleRef) string {
	if bundle.Address == "" {
		return command.EmptyCell
	}
	return bundle.Address
}
