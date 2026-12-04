package stack

import (
	"github.com/spf13/cobra"

	"github.com/sntns/nemo/cli/command"
	"github.com/sntns/nemo/cli/command/completion"
	"github.com/sntns/nemo/cli/command/formatter"
	"github.com/sntns/nemo/cli/command/progress"
	"github.com/sntns/nemo/pkg/nemo"
)

type upOptions struct {
	file  string
	only  []string
	purge bool
	force bool
	all   bool
}

// NewUpCommand returns the command that brings a stack to its manifest.
func NewUpCommand(nemoCli command.Cli) *cobra.Command {
	var opts upOptions
	cmd := &cobra.Command{
		Use:   "up [INSTALLATION...]",
		Short: "Bring a stack to its manifest: install, upgrade, and uninstall what it no longer has",
		Example: `  nemo up                  # the current stack
  nemo up api              # that installation alone, as the manifest has it
  nemo up --stack staging
  nemo up -f manifest.yaml`,
		Args:              cobra.ArbitraryArgs,
		ValidArgsFunction: completion.ManifestInstallations(nemoCli),
		RunE: func(cmd *cobra.Command, args []string) error {
			opts.only = args
			return runUp(cmd, nemoCli, opts)
		},
	}
	cmd.Flags().StringVarP(&opts.file, "file", "f", "", "a stack's manifest, instead of a stack nemo keeps")
	cmd.Flags().BoolVar(&opts.purge, "purge", false, "also remove the volumes and the images of the bundles the stack no longer has")
	cmd.Flags().BoolVarP(&opts.all, "all", "a", false, "show the services of every installation at work, not only of those in trouble")
	cmd.Flags().BoolVar(&opts.force, "force", false, "write a stack another tool manages, Terraform: its next run undoes it")
	cmd.Flags().Bool("json", false, "print the record of the runs as JSON on stdout")
	return cmd
}

func runUp(cmd *cobra.Command, nemoCli command.Cli, opts upOptions) error {
	loaded, err := nemoCli.Stack(opts.file, "")
	if err != nil {
		return err
	}
	if err = ensureSwarm(cmd.Context(), loaded.Target, nemoCli.Err()); err != nil {
		return err
	}
	api, err := nemoCli.API(nemo.Options{Force: opts.force})
	if err != nil {
		return err
	}
	events, stop := progress.NewRenderer(nemoCli.Err(), loaded.Name+" · "+loaded.Target.Orchestrator, opts.all)
	result, err := api.Up(cmd.Context(), nemo.UpRequest{Stack: loaded, Only: opts.only, Purge: opts.purge, Progress: events})
	return formatter.Render(cmd, result, stop(err))
}
