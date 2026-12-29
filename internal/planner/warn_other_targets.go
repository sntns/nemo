package planner

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/target"
)

// warnOtherTargets warns of each other target that has a requested installation. The
// command does not change it, and nemo uninstalls it only if the user asks.
//
// The names and the address come from the records, and the user copies the command that the
// warning gives. So a warning only has plain ones.
func (p *planner) warnOtherTargets() {
	installationsByTarget := p.input.Records.ListInstallationsByOtherTarget()
	for _, targetName := range slices.Sorted(maps.Keys(installationsByTarget)) {
		isTargetRequested := slices.ContainsFunc(installationsByTarget[targetName], func(installationName string) bool {
			return isRequested(p.input.Request, installationName)
		})
		if !isTargetRequested {
			continue
		}

		targetID := target.ParseIdentity(targetName)
		isPlainTarget := isPlainText(targetID.Kind) && isPlainText(targetID.ID)
		place := quoteUnusualTarget(targetName)
		address := p.input.Records.Addresses[targetName]
		hasOneAddress := (address.Host == "") != (address.Context == "")
		if !isPlainTarget || !hasOneAddress || !isPlainText(address.Host+address.Context) {
			address = target.Address{}
		}
		if !address.IsZero() {
			place += " at " + address.String()
		}
		installationNames := []string{}
		for _, installationName := range installationsByTarget[targetName] {
			if isPlainText(installationName) {
				installationNames = append(installationNames, installationName)
			} else {
				installationNames = append(installationNames, strconv.Quote(installationName))
			}
		}

		warning := errdefs.Diagnostic{
			Severity: errdefs.SeverityWarning,
			Subject:  p.input.Stack,
			Summary:  fmt.Sprintf("the stack is also installed on %s (%s): only %s will change", place, strings.Join(installationNames, ", "), p.input.Target),
		}
		if targetName == p.input.PreviousTarget {
			warning.Detail = "After the install on the new target, the records will no longer contain what stays on the previous one. To remove it, uninstall the stack from the previous target first."
			p.warnings = append(p.warnings, warning)
			continue
		}
		warning.Remedy = errdefs.Remedy{
			Code:   errdefs.RemedyUninstallFromTarget,
			Stack:  p.input.Stack,
			Target: targetName,
		}
		// Only the orchestrator of this target can reach it. If its address is that of this
		// command, the target was replaced there.
		if targetID.Kind == p.input.Target.Kind && address != p.input.Address {
			warning.Remedy.Host = address.Host
			warning.Remedy.Context = address.Context
		}
		p.warnings = append(p.warnings, warning)
	}
}

// listTargetsWithInstallation returns the other targets that have an installation, for a
// message.
func (p *planner) listTargetsWithInstallation(installationName string) []string {
	targetNames := []string{}
	installationsByTarget := p.input.Records.ListInstallationsByOtherTarget()
	for _, targetName := range slices.Sorted(maps.Keys(installationsByTarget)) {
		if slices.Contains(installationsByTarget[targetName], installationName) {
			targetNames = append(targetNames, quoteUnusualTarget(targetName))
		}
	}
	return targetNames
}

func quoteUnusualTarget(targetName string) string {
	targetID := target.ParseIdentity(targetName)
	if isPlainText(targetID.Kind) && isPlainText(targetID.ID) {
		return targetName
	}
	return strconv.Quote(targetName)
}

// isPlainText reports whether a text only has the characters of a name or of an address. None
// of them has a meaning for a shell or for a terminal.
func isPlainText(text string) bool {
	return strings.Trim(text, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._:@/[]+-") == ""
}
