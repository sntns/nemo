package installation

import (
	"context"
	"slices"
	"strings"

	"github.com/spf13/pflag"

	"github.com/sntns/nemo/next/cli/command"
	"github.com/sntns/nemo/next/pkg/engine"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/records"
)

// addTargetFlag adds --target to a command that reads the records of one installation.
func addTargetFlag(flags *pflag.FlagSet, targetName *string) {
	flags.StringVar(targetName, "target", "", "the `TARGET` of the installation, if the stack is on several, written as in nemo stack ls: swarm:k2x9")
}

// listInstallations returns the installations of the records of a stack, on every target,
// and the name of the stack.
func listInstallations(ctx context.Context, nemoCli *command.NemoCli, stackOptions command.StackOptions) (_ []engine.InstallationInfo, stackName string, err error) {
	stack, err := nemoCli.GetStack(stackOptions)
	if err != nil {
		return nil, "", err
	}
	stackName = stack.Name
	if stack.Manifest != nil {
		stackName = stack.Manifest.Name
	}
	nemoEngine, err := nemoCli.NewEngine()
	if err != nil {
		return nil, "", err
	}
	stack, err = command.GetStackWithCurrentRecords(ctx, nemoEngine, stack)
	if err != nil {
		return nil, "", err
	}
	installationInfos, err := nemoEngine.ListInstallations(ctx, stack)
	if err != nil {
		return nil, "", err
	}
	if installationInfos == nil && stack.Manifest == nil {
		return nil, "", errdefs.Errorf(errdefs.ErrNotFound, "stack %s not found: to list the stacks, run nemo stack ls", stackName)
	}
	if installationInfos == nil {
		return nil, "", errdefs.Errorf(errdefs.ErrNotFound, "no records found for stack %s: nothing ran yet, or the records are in another location", stackName)
	}
	return installationInfos, stackName, nil
}

// findInstallation returns an installation of the records of a stack. If it is on several
// targets, the user has to choose: the outputs of one target must not be taken for those of
// another one.
func findInstallation(ctx context.Context, nemoCli *command.NemoCli, stackOptions command.StackOptions, installationName, targetName string) (engine.InstallationInfo, error) {
	installationInfos, stackName, err := listInstallations(ctx, nemoCli, stackOptions)
	if err != nil {
		return engine.InstallationInfo{}, err
	}
	installationInfos = slices.DeleteFunc(installationInfos, func(installationInfo engine.InstallationInfo) bool {
		return installationInfo.Name != installationName
	})
	if len(installationInfos) == 0 {
		return engine.InstallationInfo{}, errdefs.Errorf(errdefs.ErrNotFound, "installation %s not found in the records: to list the installations, run nemo installation ls%s", installationName, stackOptions.FormatFlags())
	}

	targetIDs := []records.TargetID{}
	targetNames := []string{}
	for _, installationInfo := range installationInfos {
		targetIDs = append(targetIDs, installationInfo.Target)
		targetNames = append(targetNames, command.FormatTarget(installationInfo.Target))
	}
	if targetName != "" {
		targetID, err := records.FindTarget(stackName, targetIDs, targetName)
		if err != nil {
			return engine.InstallationInfo{}, err
		}
		return installationInfos[slices.Index(targetIDs, targetID)], nil
	}

	// The targets where it is uninstalled only count if it is uninstalled everywhere.
	presentInfos := []engine.InstallationInfo{}
	for _, installationInfo := range installationInfos {
		if installationInfo.Present {
			presentInfos = append(presentInfos, installationInfo)
		}
	}
	if len(presentInfos) == 1 {
		return presentInfos[0], nil
	}
	if len(installationInfos) > 1 {
		return engine.InstallationInfo{}, errdefs.Errorf(errdefs.ErrInvalid, "installation %s is on several targets, %s: choose one with --target", installationName, strings.Join(targetNames, " and "))
	}
	return installationInfos[0], nil
}
