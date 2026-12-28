// Package completion suggests the arguments and the flags of the commands to a shell. A
// function that fails suggests nothing: an error would be printed on the line that the
// person types.
package completion

import (
	"context"
	"slices"
	"time"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/next/cli/command"
	"github.com/sntns/nemo/next/pkg/engine"
)

// targetTimeout is how long the shell may wait for a target.
const targetTimeout = 3 * time.Second

// StackNames suggests the saved stacks for the first argument.
func StackNames(nemoCli *command.NemoCli) cobra.CompletionFunc {
	return func(_ *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
		if len(args) > 0 {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		return listStackNames(nemoCli), cobra.ShellCompDirectiveNoFileComp
	}
}

// ManifestInstallationNames suggests the installations of the manifest that are not given
// yet.
func ManifestInstallationNames(nemoCli *command.NemoCli) cobra.CompletionFunc {
	return func(cmd *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
		stack, err := nemoCli.GetStack(getStackOptions(cmd))
		if err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		return removeGivenNames(listManifestInstallationNames(stack), args), cobra.ShellCompDirectiveNoFileComp
	}
}

// InstallationNames suggests the installations of the manifest and of the records that are
// not given yet.
func InstallationNames(nemoCli *command.NemoCli) cobra.CompletionFunc {
	return func(cmd *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
		installationNames := listInstallationNames(cmd, nemoCli)
		return removeGivenNames(installationNames, args), cobra.ShellCompDirectiveNoFileComp
	}
}

// OneInstallationName suggests the installations of the manifest and of the records for the
// first argument.
func OneInstallationName(nemoCli *command.NemoCli) cobra.CompletionFunc {
	return func(cmd *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
		if len(args) > 0 {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		return listInstallationNames(cmd, nemoCli), cobra.ShellCompDirectiveNoFileComp
	}
}

// OutputNames suggests the installations for the first argument, and the outputs of this
// installation for the second one.
func OutputNames(nemoCli *command.NemoCli) cobra.CompletionFunc {
	return func(cmd *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
		if len(args) == 0 {
			return listInstallationNames(cmd, nemoCli), cobra.ShellCompDirectiveNoFileComp
		}
		if len(args) > 1 {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		stack, err := nemoCli.GetStack(getStackOptions(cmd))
		if err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		outputNames := []string{}
		for _, installationInfo := range listRecordedInstallations(cmd.Context(), nemoCli, stack) {
			if installationInfo.Name != args[0] {
				continue
			}
			for _, output := range installationInfo.Outputs {
				outputNames = append(outputNames, output.Name)
			}
		}
		slices.Sort(outputNames)
		return slices.Compact(outputNames), cobra.ShellCompDirectiveNoFileComp
	}
}

// ServiceNames suggests the services that the target has now and that are not given yet:
// those of --installation, or all. It connects to the target.
func ServiceNames(nemoCli *command.NemoCli) cobra.CompletionFunc {
	return func(cmd *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
		stack, err := nemoCli.GetStack(getStackOptions(cmd))
		if err != nil || stack.Manifest == nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		nemoEngine, err := nemoCli.NewEngine()
		if err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		ctx, cancel := context.WithTimeout(cmd.Context(), targetTimeout)
		defer cancel()
		services, err := nemoEngine.ListServices(ctx, stack)
		if err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}

		installationName := getFlag(cmd, "installation")
		serviceNames := []string{}
		for _, service := range services {
			if installationName == "" || service.Installation == installationName {
				serviceNames = append(serviceNames, service.Name)
			}
		}
		slices.Sort(serviceNames)
		return removeGivenNames(slices.Compact(serviceNames), args), cobra.ShellCompDirectiveNoFileComp
	}
}

// RegisterFlags adds the suggestions of the flags that several commands have.
func RegisterFlags(cmd *cobra.Command, nemoCli *command.NemoCli) {
	completionFuncs := map[string]cobra.CompletionFunc{
		"stack": func(*cobra.Command, []string, string) ([]cobra.Completion, cobra.ShellCompDirective) {
			return listStackNames(nemoCli), cobra.ShellCompDirectiveNoFileComp
		},
		"installation": func(cmd *cobra.Command, _ []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
			return listInstallationNames(cmd, nemoCli), cobra.ShellCompDirectiveNoFileComp
		},
		"orchestrator": func(*cobra.Command, []string, string) ([]cobra.Completion, cobra.ShellCompDirective) {
			nemoEngine, err := nemoCli.NewEngine()
			if err != nil {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			return nemoEngine.ListOrchestrators(), cobra.ShellCompDirectiveNoFileComp
		},
		"driver": func(*cobra.Command, []string, string) ([]cobra.Completion, cobra.ShellCompDirective) {
			nemoEngine, err := nemoCli.NewEngine()
			if err != nil {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			return nemoEngine.ListDrivers(), cobra.ShellCompDirectiveNoFileComp
		},
		"format":   cobra.FixedCompletions([]string{command.FormatJSON}, cobra.ShellCompDirectiveNoFileComp),
		"progress": cobra.FixedCompletions([]string{command.FormatJSON, command.ProgressPlain}, cobra.ShellCompDirectiveNoFileComp),
	}
	for flagName, completionFunc := range completionFuncs {
		if cmd.Flags().Lookup(flagName) != nil {
			cobra.CheckErr(cmd.RegisterFlagCompletionFunc(flagName, completionFunc))
		}
	}
	for _, subcommand := range cmd.Commands() {
		RegisterFlags(subcommand, nemoCli)
	}
}

func listStackNames(nemoCli *command.NemoCli) []string {
	stackNames, err := nemoCli.ManifestStore().List()
	if err != nil {
		return nil
	}
	return stackNames
}

func listInstallationNames(cmd *cobra.Command, nemoCli *command.NemoCli) []string {
	stack, err := nemoCli.GetStack(getStackOptions(cmd))
	if err != nil {
		return nil
	}
	installationNames := listManifestInstallationNames(stack)
	for _, installationInfo := range listRecordedInstallations(cmd.Context(), nemoCli, stack) {
		if installationInfo.Present {
			installationNames = append(installationNames, installationInfo.Name)
		}
	}
	slices.Sort(installationNames)
	return slices.Compact(installationNames)
}

func listManifestInstallationNames(stack engine.Stack) []string {
	installationNames := []string{}
	if stack.Manifest == nil {
		return installationNames
	}
	for _, installation := range stack.Manifest.Installations {
		installationNames = append(installationNames, installation.Name)
	}
	slices.Sort(installationNames)
	return installationNames
}

func listRecordedInstallations(ctx context.Context, nemoCli *command.NemoCli, stack engine.Stack) []engine.InstallationInfo {
	nemoEngine, err := nemoCli.NewEngine()
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, targetTimeout)
	defer cancel()
	installationInfos, err := nemoEngine.ListInstallations(ctx, stack)
	if err != nil {
		return nil
	}
	return installationInfos
}

func removeGivenNames(names, givenNames []string) []string {
	return slices.DeleteFunc(names, func(name string) bool {
		return slices.Contains(givenNames, name)
	})
}

// getStackOptions returns the stack of the command line that is typed.
func getStackOptions(cmd *cobra.Command) command.StackOptions {
	return command.StackOptions{
		File: getFlag(cmd, "file"),
		Name: getFlag(cmd, "stack"),
	}
}

// getFlag returns the value of a flag, or an empty text if the command does not have it.
func getFlag(cmd *cobra.Command, name string) string {
	flag := cmd.Flags().Lookup(name)
	if flag == nil {
		return ""
	}
	return flag.Value.String()
}
