package stack

import (
	"os"
	"slices"

	"github.com/cnabio/cnab-go/valuesource"
	"github.com/spf13/cobra"

	"github.com/sntns/nemo/cli/command"
	"github.com/sntns/nemo/cli/command/completion"
	"github.com/sntns/nemo/opts"
	"github.com/sntns/nemo/pkg/credentials"
)

type setOptions struct {
	name        string
	remote      string
	parameters  []string
	credentials []string
}

func newSetCommand(nemoCli command.Cli) *cobra.Command {
	var options setOptions
	cmd := &cobra.Command{
		Use:               "set [NAME]",
		ValidArgsFunction: completion.Stacks(nemoCli),
		Short:             "Change a stack, the current one by default",
		Example:           `  nemo stack set --remote "oci:$PWD/build/bundles/{{ .Component }}.oci" --param region=eu6 --credential token=env:TOKEN`,
		Args:              cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			options.name = optional(args)
			return runSet(nemoCli, options)
		},
	}
	cmd.Flags().StringVar(&options.remote, "remote", "", "where the bundles given by version are: docker://…/{{ .Component }}:{{ .Version }} or oci:…/{{ .Component }}.oci")
	cmd.Flags().StringArrayVar(&options.parameters, "param", nil, "parameter of the stack, NAME=VALUE (repeatable)")
	cmd.Flags().StringArrayVar(&options.credentials, "credential", nil, "credential of the stack, NAME=KEY:VALUE with KEY a CNAB source, path, env, command or value (repeatable)")
	return cmd
}

func runSet(nemoCli command.Cli, options setOptions) error {
	changed, err := nemoCli.Stack("", options.name)
	if err != nil {
		return err
	}
	if options.remote != "" {
		changed.Remote = options.remote
	}
	values, err := opts.KeyValues("--param", options.parameters)
	if err != nil {
		return err
	}
	if len(values) > 0 && changed.Parameters == nil {
		changed.Parameters = map[string]string{}
	}
	for name, value := range values {
		changed.Parameters[name] = value
	}
	sources, err := opts.KeyValues("--credential", options.credentials)
	if err != nil {
		return err
	}
	workingDirectory, err := os.Getwd()
	if err != nil {
		return err
	}
	for name, text := range sources {
		strategy, err := credentials.Parse(name, text)
		if err != nil {
			return err
		}
		changed.Credentials = slices.DeleteFunc(changed.Credentials, func(given valuesource.Strategy) bool { return given.Name == name })
		changed.Credentials = append(changed.Credentials, credentials.Absolute(strategy, workingDirectory))
	}
	store, err := nemoCli.StackStore()
	if err != nil {
		return err
	}
	return store.Save(changed, "")
}
