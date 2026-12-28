package installation

import (
	"context"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/next/cli/command"
	"github.com/sntns/nemo/next/cli/command/completion"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/records"
)

type runsOptions struct {
	name   string
	stack  command.StackOptions
	output command.OutputOptions
}

func newRunsCommand(nemoCli *command.NemoCli) *cobra.Command {
	var opts runsOptions

	cmd := &cobra.Command{
		Use:   "runs INSTALLATION",
		Short: "List the last runs of an installation, oldest first",
		Long: `List the last runs of an installation, oldest first. A run is one execution of the installer of its
bundle: an install, an upgrade, an uninstall, or a custom action that modifies the installation.`,
		Args:              command.ExactArgs(1),
		ValidArgsFunction: completion.OneInstallationName(nemoCli),
		RunE: func(cmd *cobra.Command, args []string) error {
			opts.name = args[0]
			err := runRuns(cmd.Context(), nemoCli, opts)
			return opts.output.HandleError(nemoCli, err)
		},
	}

	flags := cmd.Flags()
	opts.stack.AddFlags(flags)
	opts.output.AddFormatFlag(flags)
	return cmd
}

func runRuns(ctx context.Context, nemoCli *command.NemoCli, opts runsOptions) error {
	stack, err := nemoCli.GetStack(opts.stack)
	if err != nil {
		return err
	}
	nemoEngine, err := nemoCli.NewEngine()
	if err != nil {
		return err
	}
	stack, err = command.GetStackWithCurrentRecords(ctx, nemoEngine, stack)
	if err != nil {
		return err
	}
	stackRecords, _, err := nemoEngine.GetRecords(ctx, stack)
	if err != nil {
		return err
	}
	if stackRecords == nil && stack.Manifest == nil {
		return errdefs.Errorf(errdefs.ErrNotFound, "stack %s not found: to list the stacks, run nemo stack ls", stack.Name)
	}
	if stackRecords == nil {
		return errdefs.Errorf(errdefs.ErrNotFound, "no records found for this stack: nothing ran yet, or the records are in another location")
	}
	runs, ok := stackRecords.ListRuns(opts.name)
	if !ok {
		return errdefs.Errorf(errdefs.ErrNotFound, "installation %s not found in the records of stack %s", opts.name, stackRecords.Name)
	}
	if runs == nil {
		runs = []records.Run{} // [] in JSON, not null
	}

	// The target is shown only if a run has one.
	hasTargets := false
	for _, run := range runs {
		if !run.Target.IsZero() {
			hasTargets = true
		}
	}
	header := []string{"STARTED", "ACTION", "VERSION", "RESULT", "TOOK"}
	if hasTargets {
		header = append(header, "TARGET")
	}
	header = append(header, "MESSAGE")

	rows := [][]string{header}
	for _, run := range runs {
		duration := ""
		if !run.Ended.IsZero() {
			duration = run.Ended.Sub(run.Created).Round(100 * time.Millisecond).String()
		}
		row := []string{
			run.Created.Local().Format(time.DateTime),
			run.Action,
			run.Version,
			command.FormatRunStatus(run.Status),
			duration,
		}
		if hasTargets {
			row = append(row, command.FormatTarget(run.Target))
		}
		row = append(row, strings.Join(strings.Fields(run.Message), " "))
		rows = append(rows, row)
	}
	return opts.output.PrintResult(nemoCli, runs, command.FormatTable(rows))
}
