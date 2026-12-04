package stack

import (
	"errors"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/cli/command"
	"github.com/sntns/nemo/cli/command/formatter"
	"github.com/sntns/nemo/cli/command/progress"
	"github.com/sntns/nemo/pkg/nemo"
	"github.com/sntns/nemo/pkg/stack"
)

type downOptions struct {
	file  string
	purge bool
	force bool
	all   bool
}

// NewDownCommand returns the command that uninstalls every installation of
// a stack.
func NewDownCommand(nemoCli command.Cli) *cobra.Command {
	var opts downOptions
	cmd := &cobra.Command{
		Use:     "down",
		Short:   "Uninstall every installation of a stack",
		Example: "  nemo down                     # the current stack\n  nemo down --stack demo --purge\n  nemo down -f manifest.yaml",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runDown(cmd, nemoCli, opts)
		},
	}
	cmd.Flags().StringVarP(&opts.file, "file", "f", "", "a stack's manifest")
	cmd.Flags().BoolVar(&opts.purge, "purge", false, "also remove the volumes and the images")
	cmd.Flags().BoolVarP(&opts.all, "all", "a", false, "show the services of every installation at work, not only of those in trouble")
	cmd.Flags().BoolVar(&opts.force, "force", false, "write a stack another tool manages, Terraform: its next run undoes it")
	cmd.Flags().Bool("json", false, "print the record of the runs as JSON on stdout")
	return cmd
}

// runDown removes a stack: it needs only its name, given, read from its
// manifest, or the current one's.
func runDown(cmd *cobra.Command, nemoCli command.Cli, opts downOptions) error {
	name := nemoCli.Options().Stack
	if opts.file != "" && name != "" {
		return errors.New("give the stack file or the stack's name, not both")
	}
	var manifest *stack.Stack
	if opts.file != "" || name == "" {
		loaded, err := nemoCli.Stack(opts.file, "")
		if err != nil {
			return err
		}
		name, manifest = loaded.Name, &loaded
	}
	api, err := nemoCli.API(nemo.Options{Force: opts.force})
	if err != nil {
		return err
	}
	events, stop := progress.NewRenderer(nemoCli.Err(), name, opts.all)
	result, err := api.Down(cmd.Context(), nemo.DownRequest{Name: name, Manifest: manifest, Purge: opts.purge, Progress: events})
	return formatter.Render(cmd, result, stop(err))
}
