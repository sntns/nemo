package stack

import (
	"context"
	"fmt"
	"maps"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/next/cli/command"
	"github.com/sntns/nemo/next/cli/command/completion"
	"github.com/sntns/nemo/next/cli/command/progress"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/manifest"
)

type setOptions struct {
	name   string
	remote string
	inputs command.InputOptions
	lock   command.LockOptions
}

func newSetCommand(nemoCli *command.NemoCli) *cobra.Command {
	var opts setOptions

	cmd := &cobra.Command{
		Use:   "set [NAME]",
		Short: "Change the saved manifest of a stack, by default the current one",
		Long: `Change the parameters, the credentials or the remote of the saved manifest of a stack, by default
the current one. What the flags do not give stays as it is. Nothing is deployed: nemo up does it.

The parameters and the credentials are those of the stack, for every bundle that declares them. If
the manifest also gives one to an installation, this installation keeps its own: to change it, use
nemo installation upgrade.`,
		Example: `  nemo stack set --param region=eu6 --credential token=env:TOKEN
  nemo stack set shop --remote docker://mirror.example.com/shop/{{.Component}}:{{.Version}}`,
		Args:              command.RequiresRangeArgs(0, 1),
		ValidArgsFunction: completion.StackNames(nemoCli),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				opts.name = args[0]
			}
			return runSet(cmd.Context(), nemoCli, opts)
		},
	}

	flags := cmd.Flags()
	flags.StringVar(&opts.remote, "remote", "", "the `ADDRESS` of the bundles that only have a version, such as docker://registry.example.com/shop/{{.Component}}:{{.Version}}")
	opts.inputs.AddFlags(flags)
	opts.lock.AddFlags(flags)
	return cmd
}

func runSet(ctx context.Context, nemoCli *command.NemoCli, opts setOptions) error {
	parameters, err := opts.inputs.ParseParameters()
	if err != nil {
		return err
	}
	newCredentials, err := opts.inputs.ParseCredentials()
	if err != nil {
		return err
	}
	if opts.remote == "" && len(parameters) == 0 && len(newCredentials) == 0 {
		return errdefs.Errorf(errdefs.ErrInvalid, "nothing to change: give --remote, --param or --credential")
	}
	// The manifest is saved, then read from another folder.
	remote := manifest.MakeAddressAbsolute(opts.remote, "")

	stack, err := nemoCli.GetStackWithManifest(ctx, command.StackOptions{Name: opts.name})
	if err != nil {
		return err
	}
	stackName := stack.Manifest.Name
	unlockManifest, err := nemoCli.LockManifest(ctx, stackName, "stack set", opts.lock, progress.NewTextPrinter(nemoCli.Err()))
	if err != nil {
		return err
	}
	defer unlockManifest()

	err = nemoCli.ManifestStore().Update(stackName, func(stackManifest *manifest.Manifest) {
		if remote != "" {
			stackManifest.Remote = remote
		}
		if stackManifest.Parameters == nil {
			stackManifest.Parameters = map[string]manifest.Value{}
		}
		maps.Copy(stackManifest.Parameters, parameters)
		for _, newCredential := range newCredentials {
			credentials := []manifest.Credential{}
			for _, credential := range stackManifest.Credentials {
				if credential.Name != newCredential.Name {
					credentials = append(credentials, credential)
				}
			}
			stackManifest.Credentials = append(credentials, newCredential)
		}
	})
	if err != nil {
		return err
	}
	stackFlags := command.StackOptions{Name: opts.name}.FormatFlags()
	_, _ = fmt.Fprintf(nemoCli.Err(), "Changed the manifest of stack %s. To apply it, run nemo up%s\n", stackName, stackFlags)
	return nil
}
