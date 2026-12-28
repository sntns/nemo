package installation

import (
	"context"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/next/cli/command"
	"github.com/sntns/nemo/next/cli/command/completion"
	"github.com/sntns/nemo/next/pkg/engine"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/records"
)

type invokeOptions struct {
	name   string
	action string
	stack  command.StackOptions
	inputs command.InputOptions
	lock   command.LockOptions
	output command.OutputOptions
}

func newInvokeCommand(nemoCli *command.NemoCli) *cobra.Command {
	var opts invokeOptions

	cmd := &cobra.Command{
		Use:   "invoke INSTALLATION ACTION",
		Short: "Run a custom action of a bundle on an installation, such as io.cnab.status or a backup",
		Long: `Run a custom action that the bundle of an installation declares. nemo bundle inspect lists the
actions of a bundle. The action runs with the bundle and the parameters that are installed, and
does not change them. The lines that the action prints go to stdout, then its outputs. An action
that modifies the installation is recorded: nemo installation runs lists it.

The sensitive outputs are hidden, except with --format json, for a program that needs them.`,
		Example: `  nemo installation invoke web io.cnab.status
  nemo installation invoke database backup --param target=nightly`,
		Args:              command.ExactArgs(2),
		ValidArgsFunction: completion.OneInstallationName(nemoCli),
		RunE: func(cmd *cobra.Command, args []string) error {
			opts.name, opts.action = args[0], args[1]
			err := runInvoke(cmd.Context(), nemoCli, opts)
			return opts.output.HandleError(nemoCli, command.AddUnlockHint(err, opts.stack.File))
		},
	}

	flags := cmd.Flags()
	opts.stack.AddFlags(flags)
	opts.inputs.AddFlags(flags)
	opts.lock.AddFlags(flags)
	opts.output.AddFlags(flags)
	flags.Lookup("format").Usage = "print the result or the error as JSON on stdout, with the value of the sensitive outputs"
	return cmd
}

func runInvoke(ctx context.Context, nemoCli *command.NemoCli, opts invokeOptions) error {
	if records.IsBuiltInAction(opts.action) {
		return errdefs.Errorf(errdefs.ErrInvalid, "the action %s has its own command: nemo installation %s %s%s", opts.action, opts.action, opts.name, opts.stack.FormatFlags())
	}
	stack, err := nemoCli.GetStackWithManifest(ctx, opts.stack)
	if err != nil {
		return err
	}
	callerInputs, err := opts.inputs.ParseCallerInputs()
	if err != nil {
		return err
	}
	nemoEngine, err := nemoCli.NewEngine(opts.lock.EngineOption())
	if err != nil {
		return err
	}
	stack, err = command.GetStackWithCurrentRecords(ctx, nemoEngine, stack)
	if err != nil {
		return err
	}

	printer := &invocationPrinter{
		out:          nemoCli.Out(),
		progress:     opts.output.NewProgressPrinter(nemoCli),
		jsonResult:   opts.output.Format == command.FormatJSON,
		jsonProgress: opts.output.Progress == command.FormatJSON,
	}
	invocation, err := nemoEngine.Invoke(ctx, stack, opts.name, opts.action, engine.InvokeOptions{
		Events:       printer,
		CallerInputs: callerInputs,
	})
	if err != nil {
		return err
	}
	if printer.writeErr != nil {
		return printer.writeErr
	}

	if invocation.Status != nil {
		return opts.output.PrintResult(nemoCli, invocation, strings.Join(invocation.Status.FormatLines(), "\n")+"\n")
	}
	if len(invocation.DisplayedOutputs) == 0 {
		return opts.output.PrintJSONResult(nemoCli, invocation)
	}

	rows := [][]string{
		{"OUTPUT", "VALUE"},
	}
	for _, outputName := range slices.Sorted(maps.Keys(invocation.DisplayedOutputs)) {
		rows = append(rows, []string{outputName, invocation.DisplayedOutputs[outputName]})
	}
	return opts.output.PrintResult(nemoCli, invocation, command.FormatTable(rows))
}

// invocationPrinter prints the log of the installer on stdout, and the other
// events as progress. With --format json, stdout only has the result, and the
// log is printed as progress too.
type invocationPrinter struct {
	out          io.Writer
	progress     event.Sink
	jsonResult   bool
	jsonProgress bool
	// writeErr is the first error of a write on stdout.
	writeErr error
}

func (p *invocationPrinter) Emit(e event.Event) {
	if e.Kind != event.Log || p.jsonResult {
		p.progress.Emit(e)
		return
	}
	if _, err := fmt.Fprintln(p.out, e.Text); err != nil && p.writeErr == nil {
		p.writeErr = err
	}
	if p.jsonProgress {
		p.progress.Emit(e)
	}
}
