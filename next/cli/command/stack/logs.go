package stack

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"sync"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/next/cli/command"
	"github.com/sntns/nemo/next/cli/command/completion"
	"github.com/sntns/nemo/next/pkg/engine"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/orchestrator"
)

type logsOptions struct {
	services     []string
	installation string
	stack        command.StackOptions
	follow       bool
	tail         string
	noPrefix     bool
}

// NewLogsCommand returns the "nemo logs" command.
func NewLogsCommand(nemoCli *command.NemoCli) *cobra.Command {
	var opts logsOptions

	cmd := &cobra.Command{
		Use:   "logs [SERVICE...]",
		Short: "Print the logs of all the services of a stack, or of the given services",
		Example: `  nemo logs --stack shop --follow
  nemo logs -f shop.yaml postgres --tail 100
  nemo logs --installation api`,
		ValidArgsFunction: completion.ServiceNames(nemoCli),
		RunE: func(cmd *cobra.Command, args []string) error {
			opts.services = args
			return runLogs(cmd.Context(), nemoCli, opts)
		},
	}

	flags := cmd.Flags()
	opts.stack.AddFlags(flags)
	flags.StringVar(&opts.installation, "installation", "", "print only the logs of the services of this `INSTALLATION`")
	flags.BoolVar(&opts.follow, "follow", false, "follow the logs until interrupted with Ctrl-C")
	flags.StringVarP(&opts.tail, "tail", "n", "all", "the `NUMBER` of lines to show from the end of the logs of each service, or all")
	flags.BoolVar(&opts.noPrefix, "no-log-prefix", false, "do not print the name of the service before each line")
	return cmd
}

func runLogs(ctx context.Context, nemoCli *command.NemoCli, opts logsOptions) error {
	stack, err := nemoCli.GetStackWithManifest(ctx, opts.stack)
	if err != nil {
		// The user may expect the -f of docker compose logs, which follows them.
		var pathError *fs.PathError
		if errors.As(err, &pathError) && pathError.Path == opts.stack.File {
			return fmt.Errorf("%w\n  -f gives the manifest of the stack. To follow the logs, use --follow", err)
		}
		return err
	}
	nemoEngine, err := nemoCli.NewEngine()
	if err != nil {
		return err
	}

	engineOptions := engine.LogsOptions{
		LogOptions: orchestrator.LogOptions{
			Installation: opts.installation,
			Follow:       opts.follow,
			Tail:         opts.tail,
		},
	}
	printer := &logPrinter{out: nemoCli.Out(), noPrefix: opts.noPrefix}
	err = nemoEngine.Logs(ctx, stack, opts.services, engineOptions, printer.newServiceWriter)
	if opts.follow && ctx.Err() != nil {
		return nil // following ends with a ^C
	}
	if errdefs.IsNotFound(err) && len(opts.services) > 0 {
		return fmt.Errorf("%w: to list the services, run nemo status --all%s", err, opts.stack.FormatFlags())
	}
	return err
}

// logPrinter prints the lines of several services, each after the name of its
// service, as docker compose logs does.
type logPrinter struct {
	out      io.Writer
	noPrefix bool

	mu          sync.Mutex
	prefixWidth int
}

// newServiceWriter returns the writer for the log of a service. The engine asks
// for all of them before it writes to any.
func (p *logPrinter) newServiceWriter(service string) io.WriteCloser {
	p.prefixWidth = max(p.prefixWidth, len(service))
	return &serviceWriter{printer: p, service: service}
}

func (p *logPrinter) printLine(service string, line []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.noPrefix {
		line = fmt.Appendf(nil, "%-*s  | %s", p.prefixWidth, service, line)
	}
	_, err := p.out.Write(line)
	return err
}

// serviceWriter splits the log of a service into lines, which logPrinter prints.
type serviceWriter struct {
	printer *logPrinter
	service string
	buffer  []byte
}

// Write prints the lines that are complete and keeps the rest.
func (w *serviceWriter) Write(data []byte) (int, error) {
	w.buffer = append(w.buffer, data...)
	for {
		end := bytes.IndexByte(w.buffer, '\n')
		if end < 0 {
			return len(data), nil
		}
		if err := w.printer.printLine(w.service, w.buffer[:end+1]); err != nil {
			return 0, err
		}
		w.buffer = w.buffer[end+1:]
	}
}

// Close prints the last line if it has no end.
func (w *serviceWriter) Close() error {
	if len(w.buffer) == 0 {
		return nil
	}
	return w.printer.printLine(w.service, append(w.buffer, '\n'))
}
