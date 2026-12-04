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
	"github.com/sntns/nemo/cli/command/bundle"
	"github.com/sntns/nemo/cli/command/completion"
	"github.com/sntns/nemo/cli/command/formatter"
	"github.com/sntns/nemo/cli/command/installation"
	"github.com/sntns/nemo/cli/command/progress"
	cliflags "github.com/sntns/nemo/cli/flags"
	"github.com/sntns/nemo/cli/version"
	"github.com/sntns/nemo/pkg/nemo"
	"github.com/sntns/nemo/pkg/stack"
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
	cmd.AddGroup(
		&cobra.Group{ID: "stacks", Title: "Stacks:"},
		&cobra.Group{ID: "installations", Title: "Installations:"},
		&cobra.Group{ID: "bundles", Title: "Bundles:"},
	)
	cobra.EnableCommandSorting = false
	for _, group := range []struct {
		id       string
		commands []*cobra.Command
	}{
		{"stacks", []*cobra.Command{up(nemoCli), down(nemoCli), status(nemoCli), logs(nemoCli), stackCommand(nemoCli)}},
		{"installations", []*cobra.Command{installation.NewInstallationCommand(nemoCli)}},
		{"bundles", []*cobra.Command{bundle.NewBundleCommand(nemoCli)}},
	} {
		for _, child := range group.commands {
			child.GroupID = group.id
			cmd.AddCommand(child)
		}
	}
	cmd.AddCommand(reference())
	_ = cmd.RegisterFlagCompletionFunc("stack", completion.Stacks(nemoCli))
	return cmd
}

// up brings a stack to its manifest.
func up(nemoCli command.Cli) *cobra.Command {
	var (
		file  string
		purge bool
		force bool
		all   bool
	)
	cmd := &cobra.Command{
		Use:   "up [INSTALLATION...]",
		Short: "Bring a stack to its manifest: install, upgrade, and uninstall what it no longer has",
		Example: `  nemo up                  # the current stack
  nemo up api              # that installation alone, as the manifest has it
  nemo up --stack staging
  nemo up -f manifest.yaml`,
		Args:              cobra.ArbitraryArgs,
		ValidArgsFunction: completion.ManifestInstallations(nemoCli),
		RunE: func(cmd *cobra.Command, arguments []string) error {
			loaded, err := nemoCli.Stack(file, "")
			if err != nil {
				return err
			}
			if err = ensureSwarm(cmd.Context(), loaded.Target, cmd.ErrOrStderr()); err != nil {
				return err
			}
			api, err := nemoCli.API(nemo.Options{Force: force})
			if err != nil {
				return err
			}
			events, stop := progress.NewRenderer(nemoCli.Err(), loaded.Name+" · "+loaded.Target.Orchestrator, all)
			result, err := api.Up(cmd.Context(), nemo.UpRequest{Stack: loaded, Only: arguments, Purge: purge, Progress: events})
			return formatter.Render(cmd, result, stop(err))
		},
	}
	cmd.Flags().StringVarP(&file, "file", "f", "", "a stack's manifest, instead of a stack nemo keeps")
	cmd.Flags().BoolVar(&purge, "purge", false, "also remove the volumes and the images of the bundles the stack no longer has")
	cmd.Flags().BoolVarP(&all, "all", "a", false, "show the services of every installation at work, not only of those in trouble")
	cmd.Flags().BoolVar(&force, "force", false, "write a stack another tool manages, Terraform: its next run undoes it")
	cmd.Flags().Bool("json", false, "print the record of the runs as JSON on stdout")
	return cmd
}

// down removes a stack: it needs only its name, given, read from its
// manifest, or the current one's.
func down(nemoCli command.Cli) *cobra.Command {
	var (
		file  string
		purge bool
		force bool
		all   bool
	)
	cmd := &cobra.Command{
		Use:     "down",
		Short:   "Uninstall every installation of a stack",
		Example: "  nemo down                     # the current stack\n  nemo down --stack demo --purge\n  nemo down -f manifest.yaml",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, arguments []string) error {
			name := nemoCli.Options().Stack
			if file != "" && name != "" {
				return errors.New("give the stack file or the stack's name, not both")
			}
			var manifest *stack.Stack
			if file != "" || name == "" {
				loaded, err := nemoCli.Stack(file, "")
				if err != nil {
					return err
				}
				name, manifest = loaded.Name, &loaded
			}
			api, err := nemoCli.API(nemo.Options{Force: force})
			if err != nil {
				return err
			}
			events, stop := progress.NewRenderer(nemoCli.Err(), name, all)
			result, err := api.Down(cmd.Context(), nemo.DownRequest{Name: name, Manifest: manifest, Purge: purge, Progress: events})
			return formatter.Render(cmd, result, stop(err))
		},
	}
	cmd.Flags().StringVarP(&file, "file", "f", "", "a stack's manifest")
	cmd.Flags().BoolVar(&purge, "purge", false, "also remove the volumes and the images")
	cmd.Flags().BoolVarP(&all, "all", "a", false, "show the services of every installation at work, not only of those in trouble")
	cmd.Flags().BoolVar(&force, "force", false, "write a stack another tool manages, Terraform: its next run undoes it")
	cmd.Flags().Bool("json", false, "print the record of the runs as JSON on stdout")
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
