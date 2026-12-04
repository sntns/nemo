package main

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/cnabio/cnab-go/valuesource"
	"github.com/spf13/cobra"

	"github.com/sntns/nemo/cli/command"
	"github.com/sntns/nemo/pkg/credentials"
	"github.com/sntns/nemo/pkg/stack"
	"github.com/sntns/nemo/pkg/storage/file"
)

// completeStacks completes the first argument with the names of the stacks
// nemo keeps.
func completeStacks(nemoCli command.Cli) cobra.CompletionFunc {
	return func(_ *cobra.Command, arguments []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
		store, err := nemoCli.StackStore()
		if len(arguments) > 0 || err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		names, _ := store.List()
		return names, cobra.ShellCompDirectiveNoFileComp
	}
}

// optional is the argument given, or nothing.
func optional(arguments []string) string {
	if len(arguments) == 0 {
		return ""
	}
	return arguments[0]
}

// stackCommand groups the commands on the stacks nemo keeps.
func stackCommand(nemoCli command.Cli) *cobra.Command {
	cmd := &cobra.Command{Use: "stack", Short: "Keep stacks: their manifests, in nemo's home, and the current one"}
	cmd.AddCommand(stackCreate(nemoCli), stackEdit(nemoCli), stackImport(nemoCli), stackUse(nemoCli), stackList(nemoCli), stackInspect(nemoCli), stackSet(nemoCli), stackRemove(nemoCli))
	return cmd
}

func stackImport(nemoCli command.Cli) *cobra.Command {
	var name, format, remote string
	var yes bool
	cmd := &cobra.Command{
		Use:   "import FILE",
		Short: "Keep a stack from its manifest, YAML or JSON, and make it the current one",
		Long: `Keep a stack from its manifest, YAML or JSON, and make it the current one. In a
terminal, the editor opens on its review first: what the manifest misses is
marked, and can be completed before the stack is kept. --yes keeps it as it is.`,
		Example: `  nemo stack import stack.yaml --name staging
  nemo stack import stack.yaml --remote "oci:$PWD/build/bundles/{{ .Component }}.oci" --yes`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, arguments []string) error {
			imported, err := stack.Read(arguments[0])
			if err != nil {
				return err
			}
			if remote != "" {
				imported.Remote = remote
			}
			if name != "" {
				for i := range imported.Installations {
					imported.Installations[i].Stack = name
				}
				imported.Name = name
			}
			if format == "" {
				format = stack.YAML
				if filepath.Ext(arguments[0]) == ".json" {
					format = stack.JSON
				}
			}
			store, err := nemoCli.StackStore()
			if err != nil {
				return err
			}
			if !yes && interactive(nemoCli, "", "") == nil {
				var saved bool
				if imported, saved, err = editStack(cmd.Context(), store, imported, modeImport); err != nil || !saved {
					return cmp.Or(err, errors.New("stack not imported"))
				}
			}
			return keep(cmd, store, imported, format, "kept")
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "keep the manifest as it is, without the editor")
	cmd.Flags().StringVar(&name, "name", "", "name of the stack, over the manifest's")
	cmd.Flags().StringVar(&remote, "remote", "", "where the bundles given by version are, over the manifest's: where they were built or pushed")
	cmd.Flags().StringVar(&format, "format", "", "format to keep it in, yaml or json (default: the file's)")
	return cmd
}

func stackUse(nemoCli command.Cli) *cobra.Command {
	return &cobra.Command{
		Use:               "use NAME",
		ValidArgsFunction: completeStacks(nemoCli),
		Short:             "Make a stack the current one, which up and down act on",
		Args:              cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, arguments []string) error {
			store, err := nemoCli.StackStore()
			if err != nil {
				return err
			}
			return store.Use(arguments[0])
		},
	}
}

func stackList(nemoCli command.Cli) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List the stacks, the current one marked",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, arguments []string) error {
			store, err := nemoCli.StackStore()
			if err != nil {
				return err
			}
			names, err := store.List()
			if err != nil {
				return err
			}
			current, err := store.Current()
			for _, name := range names {
				mark := " "
				if name == current {
					mark = "*"
				}
				fmt.Fprintln(cmd.OutOrStdout(), mark, name)
			}
			return err
		},
	}
}

func stackInspect(nemoCli command.Cli) *cobra.Command {
	var format string
	cmd := &cobra.Command{
		Use:               "inspect [NAME]",
		ValidArgsFunction: completeStacks(nemoCli),
		Short:             "Print the manifest of a stack, the current one by default",
		Args:              cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, arguments []string) error {
			inspected, err := nemoCli.Stack("", optional(arguments))
			if err != nil {
				return err
			}
			if format == "" {
				store, err := nemoCli.StackStore()
				if err != nil {
					return err
				}
				path, err := store.Path(inspected.Name)
				if err != nil {
					return err
				}
				format = filepath.Ext(path)[1:]
			}
			data, err := stack.Encode(inspected, format)
			if err != nil {
				return err
			}
			_, err = cmd.OutOrStdout().Write(data)
			return err
		},
	}
	cmd.Flags().StringVar(&format, "format", "", "yaml or json (default: the manifest's)")
	return cmd
}

func stackSet(nemoCli command.Cli) *cobra.Command {
	var (
		remote          string
		parameters      []string
		credentialFlags []string
	)
	cmd := &cobra.Command{
		Use:               "set [NAME]",
		ValidArgsFunction: completeStacks(nemoCli),
		Short:             "Change a stack, the current one by default",
		Example:           `  nemo stack set --remote "oci:$PWD/build/bundles/{{ .Component }}.oci" --param region=eu6 --credential token=env:TOKEN`,
		Args:              cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, arguments []string) error {
			changed, err := nemoCli.Stack("", optional(arguments))
			if err != nil {
				return err
			}
			if remote != "" {
				changed.Remote = remote
			}
			values, err := pairs("--param", parameters)
			if err != nil {
				return err
			}
			if len(values) > 0 && changed.Parameters == nil {
				changed.Parameters = map[string]string{}
			}
			for name, value := range values {
				changed.Parameters[name] = value
			}
			sources, err := pairs("--credential", credentialFlags)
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
		},
	}
	cmd.Flags().StringVar(&remote, "remote", "", "where the bundles given by version are: docker://…/{{ .Component }}:{{ .Version }} or oci:…/{{ .Component }}.oci")
	cmd.Flags().StringArrayVar(&parameters, "param", nil, "parameter of the stack, NAME=VALUE (repeatable)")
	cmd.Flags().StringArrayVar(&credentialFlags, "credential", nil, "credential of the stack, NAME=KEY:VALUE with KEY a CNAB source, path, env, command or value (repeatable)")
	return cmd
}

func stackRemove(nemoCli command.Cli) *cobra.Command {
	return &cobra.Command{
		Use:               "remove NAME",
		ValidArgsFunction: completeStacks(nemoCli),
		Short:             "Forget a stack, its manifest and its installations' records, once nothing of it is installed",
		Args:              cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, arguments []string) error {
			name := arguments[0]
			store, err := nemoCli.StackStore()
			if err != nil {
				return err
			}
			home, err := nemoCli.Home()
			if err != nil {
				return err
			}
			installations, err := file.New(home).ListInstallations(cmd.Context(), name)
			if err != nil {
				return err
			}
			for _, installation := range installations {
				if !installation.IsUninstalled() {
					return fmt.Errorf("stack %s has installations: nemo down --stack %s first", name, name)
				}
			}
			return store.Remove(name)
		},
	}
}
