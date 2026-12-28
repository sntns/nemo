package command

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/pflag"

	"github.com/sntns/nemo/next/cli/command/progress"
	"github.com/sntns/nemo/next/pkg/engine"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
)

// FormatJSON is the value of --format and --progress for JSON.
const FormatJSON = "json"

// OutputOptions are the flags on how a command prints its progress, on stderr,
// and its result, on stdout.
type OutputOptions struct {
	Format   string
	Progress string
}

// AddFlags adds --format and --progress.
func (o *OutputOptions) AddFlags(flags *pflag.FlagSet) {
	o.AddFormatFlag(flags)
	flags.Var(&formatValue{value: &o.Progress}, "progress", "print the progress as JSON on stderr, one event per line")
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

// NewProgressPrinter returns the sink that prints events on stderr. --format json
// does not silence it, because the log of a CI job must show the progress.
func (o OutputOptions) NewProgressPrinter(nemoCli *NemoCli) event.Sink {
	if o.Progress == FormatJSON {
		return progress.NewJSONPrinter(nemoCli.Err())
	}
	return progress.NewTextPrinter(nemoCli.Err())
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

// PrintResult prints text, or the result as JSON with --format json.
func (o OutputOptions) PrintResult(nemoCli *NemoCli, result any, text string) error {
	if o.Format == FormatJSON {
		if err := writeJSON(nemoCli.Out(), result); err != nil {
			return writeError{err}
		}
		return nil
	}
	if _, err := io.WriteString(nemoCli.Out(), text); err != nil {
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
	var aligned strings.Builder
	writer := tabwriter.NewWriter(&aligned, 0, 0, 2, ' ', 0)
	for _, row := range rows {
		_, _ = fmt.Fprintln(writer, strings.Join(row, "\t"))
	}
	_ = writer.Flush()

	var table strings.Builder
	for line := range strings.Lines(aligned.String()) {
		table.WriteString(strings.TrimRight(line, " \n"))
		table.WriteString("\n")
	}
	return table.String()
}
