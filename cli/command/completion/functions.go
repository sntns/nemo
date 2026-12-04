// Package completion completes the commands' arguments and flags.
package completion

import (
	"slices"

	"github.com/sntns/nemo/cli/command"
	"github.com/sntns/nemo/pkg/nemo"
	"github.com/spf13/cobra"
)

// Stacks completes the first argument with the names of the stacks
// nemo keeps.
func Stacks(nemoCli command.Cli) cobra.CompletionFunc {
	return func(_ *cobra.Command, arguments []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
		store, err := nemoCli.StackStore()
		if len(arguments) > 0 || err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		names, _ := store.List()
		return names, cobra.ShellCompDirectiveNoFileComp
	}
}

// Installations completes the first argument with the installations
// nemo keeps of the stack of --stack, else of the current one.
func Installations(nemoCli command.Cli) cobra.CompletionFunc {
	return func(cmd *cobra.Command, arguments []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
		name, err := nemoCli.StackName("")
		if len(arguments) > 0 || err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		api, err := nemoCli.API(nemo.Options{})
		if err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		installations, _ := api.Installations(cmd.Context(), name)
		names := make([]cobra.Completion, 0, len(installations))
		for _, installation := range installations {
			names = append(names, installation.Name)
		}
		return names, cobra.ShellCompDirectiveNoFileComp
	}
}

// Services completes the first argument with the installations of
// the stack, the second with the services of the installation.
func Services(nemoCli command.Cli) cobra.CompletionFunc {
	return func(cmd *cobra.Command, arguments []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
		if len(arguments) != 1 {
			return Installations(nemoCli)(cmd, arguments, toComplete)
		}
		name, err := nemoCli.StackName("")
		if err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		api, err := nemoCli.API(nemo.Options{})
		if err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		current, _ := api.Status(cmd.Context(), name)
		var names []cobra.Completion
		for _, installation := range current.Installations {
			if installation.Name == arguments[0] {
				for _, service := range installation.Services {
					names = append(names, service.Name)
				}
			}
		}
		return names, cobra.ShellCompDirectiveNoFileComp
	}
}

// ManifestInstallations completes with the installations of the
// stack's manifest not given yet.
func ManifestInstallations(nemoCli command.Cli) cobra.CompletionFunc {
	return func(cmd *cobra.Command, arguments []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
		file, _ := cmd.Flags().GetString("file")
		loaded, err := nemoCli.Stack(file, "")
		if err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		var names []cobra.Completion
		for _, installation := range loaded.Installations {
			if !slices.Contains(arguments, installation.Name) {
				names = append(names, installation.Name)
			}
		}
		return names, cobra.ShellCompDirectiveNoFileComp
	}
}
