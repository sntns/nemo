package command

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/pflag"

	"github.com/sntns/nemo/next/cli/command/formatter"
	"github.com/sntns/nemo/next/cli/command/progress"
	"github.com/sntns/nemo/next/pkg/engine"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
)

const (
	// FormatJSON is the value of --format and --progress for JSON.
	FormatJSON = "json"
	// ProgressPlain is the value of --progress for lines that do not change, as in a file.
	ProgressPlain = "plain"
)

// OutputOptions are the flags on how a command prints its progress, on stderr,
// and its result, on stdout.
type OutputOptions struct {
	Format   string
	Progress string
	// AllServices shows the services of all the installations at work in the live view.
	AllServices bool
}

// AddFlags adds --format and --progress.
func (o *OutputOptions) AddFlags(flags *pflag.FlagSet) {
	o.AddFormatFlag(flags)
	flags.Var(&progressValue{value: &o.Progress}, "progress", "how to print the progress on stderr: plain, for lines that do not change, or json, for one event per line (default: a live view on a terminal, and plain elsewhere)")
}

// AddAllServicesFlag adds --all, for a command that changes several installations at once.
func (o *OutputOptions) AddAllServicesFlag(flags *pflag.FlagSet) {
	flags.BoolVarP(&o.AllServices, "all", "a", false, "show the services of all the installations at work, not only of those in trouble")
}

// AddFormatFlag adds only --format, for a command that only reads.
func (o *OutputOptions) AddFormatFlag(flags *pflag.FlagSet) {
	flags.Var(&formatValue{value: &o.Format}, "format", "print the result or the error as JSON on stdout")
}

// formatValue is the value of a flag that only accepts json.
type formatValue struct {
	value *string
}

func (f *formatValue) Set(value string) error {
	if value != "" && value != FormatJSON {
		return errors.New("must be json")
	}
	*f.value = value
	return nil
}

func (f *formatValue) String() string {
	if f.value == nil {
		return ""
	}
	return *f.value
}

func (*formatValue) Type() string { return FormatJSON }

// progressValue is the value of --progress.
type progressValue struct {
	value *string
}

func (p *progressValue) Set(value string) error {
	if value != "" && value != FormatJSON && value != ProgressPlain {
		return errors.New("must be plain or json")
	}
	*p.value = value
	return nil
}

func (p *progressValue) String() string {
	if p.value == nil {
		return ""
	}
	return *p.value
}

func (*progressValue) Type() string { return "plain|json" }

// NewLinePrinter returns the sink that prints events on stderr as lines, or as JSON. It is
// for a command that also writes on stdout while it runs: a live view would erase that.
func (o OutputOptions) NewLinePrinter(nemoCli *NemoCli) event.Sink {
	if o.Progress == FormatJSON {
		return progress.NewJSONPrinter(nemoCli.Err())
	}
	return progress.NewTextPrinter(nemoCli.Err())
}

// NewProgressPrinter returns the sink that prints events on stderr. --format json
// does not silence it, because the log of a CI job must show the progress.
func (o OutputOptions) NewProgressPrinter(nemoCli *NemoCli) event.Sink {
	environment := os.Environ()
	if o.Progress == "" && formatter.IsTerminal(nemoCli.Err()) && formatter.CanMoveCursor(environment) {
		return progress.NewLivePrinter(nemoCli.Err(), formatter.NewWriter(nemoCli.Err(), environment), o.AllServices)
	}
	return o.NewLinePrinter(nemoCli)
}

// PrintWarning prints a warning of the command itself.
func (o OutputOptions) PrintWarning(nemoCli *NemoCli, stackName, text string) {
	o.NewProgressPrinter(nemoCli).Emit(event.Event{
		Time:  time.Now(),
		Stack: stackName,
		Kind:  event.Warning,
		Text:  text,
	})
}

// writeError is the error of a write on stdout.
type writeError struct {
	error
}

func (e writeError) Unwrap() error { return e.error }

// PrintResult prints text, or the result as JSON with --format json. The text keeps its
// styles only on a terminal.
func (o OutputOptions) PrintResult(nemoCli *NemoCli, result any, text string) error {
	if o.Format == FormatJSON {
		if err := writeJSON(nemoCli.Out(), result); err != nil {
			return writeError{err}
		}
		return nil
	}
	if _, err := io.WriteString(formatter.NewWriter(nemoCli.Out(), os.Environ()), text); err != nil {
		return writeError{err}
	}
	return nil
}

// PrintJSONResult prints the result with --format json, and nothing without it:
// the progress has already shown what happened.
func (o OutputOptions) PrintJSONResult(nemoCli *NemoCli, result any) error {
	if o.Format != FormatJSON {
		return nil
	}
	if err := writeJSON(nemoCli.Out(), result); err != nil {
		return writeError{err}
	}
	return nil
}

type jsonError struct {
	Error       string              `json:"error"`
	Diagnostics errdefs.Diagnostics `json:"diagnostics,omitempty"`
}

// HandleError adds to the error of a command what to do about it, and returns it
// for main to print. With --format json, it also prints the error on stdout. If
// an apply failed on the way, it prints the result of the apply instead.
func (o OutputOptions) HandleError(nemoCli *NemoCli, err error) error {
	if err == nil {
		return nil
	}
	explainedError := ExplainError(err)
	if o.Format != FormatJSON {
		return explainedError
	}
	var stdoutError writeError
	if errors.As(err, &stdoutError) {
		return explainedError
	}

	var applyError *engine.ApplyError
	if errors.As(err, &applyError) {
		_ = writeJSON(nemoCli.Out(), applyError.Result) //nolint:errcheck // the error of the command matters more
		return explainedError
	}
	_ = writeJSON(nemoCli.Out(), jsonError{ //nolint:errcheck // the error of the command matters more
		Error:       explainedError.Error(),
		Diagnostics: errdefs.AsDiagnostics(explainedError),
	})
	return explainedError
}

func writeJSON(out io.Writer, value any) error {
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

// EmptyCell is printed in a table where there is no value.
const EmptyCell = "—"

// FormatTable aligns the columns of a table and returns it as text.
func FormatTable(rows [][]string) string {
	return strings.Join(formatter.AlignColumns(rows), "\n") + "\n"
}
