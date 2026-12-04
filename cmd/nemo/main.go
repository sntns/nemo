// Command nemo deploys CNAB bundles to Docker, with Compose or Swarm.
package main

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"syscall"

	"charm.land/lipgloss/v2"
	"github.com/spf13/cobra"
	"github.com/spf13/cobra/doc"

	"github.com/sntns/nemo/cli/command"
	"github.com/sntns/nemo/cli/command/commands"
	"github.com/sntns/nemo/cli/command/completion"
	"github.com/sntns/nemo/cli/command/formatter"
	"github.com/sntns/nemo/cli/command/progress"
	cliflags "github.com/sntns/nemo/cli/flags"
	"github.com/sntns/nemo/cli/version"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	nemoCli := command.NewNemoCli()
	if err := newNemoCommand(nemoCli).ExecuteContext(ctx); err != nil {
		if shown := (progress.ShownError{}); !errors.As(err, &shown) {
			_, _ = lipgloss.Fprintln(nemoCli.Err(), formatter.Red.Render("error:"), err)
		}
		os.Exit(1)
	}
}

func newNemoCommand(nemoCli *command.NemoCli) *cobra.Command {
	cmd := &cobra.Command{
		Use:           "nemo",
		Short:         "Deploy CNAB bundles to Docker, with Compose or Swarm",
		Version:       version.Version(),
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	cmd.SetIn(nemoCli.In())
	cmd.SetOut(nemoCli.Out())
	cmd.SetErr(nemoCli.Err())
	opts := cliflags.NewClientOptions()
	opts.InstallFlags(cmd.PersistentFlags())
	cmd.PersistentPreRunE = func(*cobra.Command, []string) error {
		return nemoCli.Initialize(opts)
	}
	commands.AddCommands(cmd, nemoCli)
	cmd.AddCommand(reference())
	_ = cmd.RegisterFlagCompletionFunc("stack", completion.Stacks(nemoCli))
	return cmd
}

// reference writes the reference of the commands, a Markdown page each, for
// the documentation.
func reference() *cobra.Command {
	return &cobra.Command{
		Use:    "reference DIRECTORY",
		Hidden: true,
		Args:   cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, arguments []string) error {
			root := cmd.Root()
			root.DisableAutoGenTag = true
			return doc.GenMarkdownTree(root, arguments[0])
		},
	}
}
