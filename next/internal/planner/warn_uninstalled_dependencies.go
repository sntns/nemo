package planner

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/plan"
)

// warnUninstalledDependencies warns of the installations that stay as they are, and that
// depend on one that the plan uninstalls. As docker compose does, the plan uninstalls what
// the command names all the same.
func (p *planner) warnUninstalledDependencies() {
	for _, installationName := range slices.Sorted(maps.Keys(p.recordedInstallations)) {
		// A run of the plan gives the installation its new dependencies, or uninstalls it.
		_, isPlanned := p.nodes[plan.NodeID(plan.KindInstallation, installationName)]
		if isPlanned || !p.isInstalledAfterPlan(installationName) {
			continue
		}

		dependencyNames := slices.Collect(maps.Values(p.recordedInstallations[installationName].Dependencies))
		dependencyNames = append(dependencyNames, p.input.ManifestDependencies[installationName]...)
		slices.Sort(dependencyNames)
		var uninstalledDependencies []string
		for _, dependencyName := range slices.Compact(dependencyNames) {
			node, isDependencyPlanned := p.nodes[plan.NodeID(plan.KindInstallation, dependencyName)]
			if !isDependencyPlanned || node.Action != plan.ActionUninstall {
				continue
			}
			// Something else than this stack gives it now.
			if slices.Contains(p.input.ExternalInstallations, dependencyName) {
				continue
			}
			uninstalledDependencies = append(uninstalledDependencies, dependencyName)
		}
		if len(uninstalledDependencies) == 0 {
			continue
		}
		p.warnings = append(p.warnings, errdefs.Diagnostic{
			Severity: errdefs.SeverityWarning,
			Subject:  installationName,
			Summary:  fmt.Sprintf("stays installed, but depends on %s, which this command uninstalls", strings.Join(uninstalledDependencies, " and ")),
		})
	}
}
