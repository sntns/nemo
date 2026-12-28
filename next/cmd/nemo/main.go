// Command nemo deploys stacks of CNAB bundles.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/next/cli/command"
	"github.com/sntns/nemo/next/cli/command/commands"
	"github.com/sntns/nemo/next/cli/command/formatter"
	"github.com/sntns/nemo/next/pkg/builtins"
	"github.com/sntns/nemo/next/pkg/engine"
)

func init() {
	// The help lists the commands in the order of commands.AddCommands.
	cobra.EnableCommandSorting = false
}

func main() {
	pluginsOption := engine.WithPlugins(builtins.Plugins())
	err := nemoMain(context.Background(), os.Args[1:], command.WithEngineOptions(pluginsOption))
	if err != nil {
		printCommandError(os.Stderr, err)
		os.Exit(1)
	}
}

func nemoMain(ctx context.Context, args []string, opts ...command.CLIOption) error {
	// The first signal stops the installers, then the command. The second one
	// kills nemo.
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	context.AfterFunc(ctx, stop)

	// Without this, nemo would die when the reader of its output leaves, as in
	// "nemo up 2>&1 | head". signal.Ignore would also work, but the programs
	// that nemo starts would inherit it.
	signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)

	nemoCli, err := command.NewNemoCli(opts...)
	if err != nil {
		return err
	}
	cmd := newNemoCommand(nemoCli)
	cmd.SetArgs(args)
	return cmd.ExecuteContext(ctx)
}

func newNemoCommand(nemoCli *command.NemoCli) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "nemo",
		Short: "Deploy stacks of CNAB bundles",
		Long: `Deploy stacks of CNAB bundles on a Docker engine, a Docker Swarm or a Kubernetes cluster.

  bundle        a package in the CNAB format: the images of an application, and what installs them
  stack         the bundles that are deployed together on a target: a Docker engine or a cluster
  manifest      the YAML file that describes a stack: its target, and its bundles with their parameters
  installation  one bundle of a stack, under the name that the manifest gives it
  records       the file where nemo writes what it installed on each target, and how each run ended

nemo keeps the records, and the manifests saved with nemo stack import, in the folder NEMO_HOME (by
default ~/.nemo). A manifest may give another location for the records, such as a bucket.`,
		Example: `  nemo up -f shop.yaml
  nemo status -f shop.yaml
  nemo down -f shop.yaml`,
		Version:       nemoCli.Version(),
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	cmd.SetOut(nemoCli.Out())
	cmd.SetErr(nemoCli.Err())
	nemoCli.AddFlags(cmd.PersistentFlags())
	commands.AddCommands(cmd, nemoCli)
	cmd.AddCommand(newReferenceCommand())
	return cmd
}

func printCommandError(stderr io.Writer, err error) {
	// Print nothing if the reader of stdout has left. A broken network
	// connection gives the same error, but it is not an os.PathError.
	var pathError *os.PathError
	if errors.As(err, &pathError) && isClosedPipe(pathError) {
		return
	}
	_, _ = fmt.Fprintln(formatter.NewWriter(stderr, os.Environ()), formatter.Red.Render("error:"), err)
}
