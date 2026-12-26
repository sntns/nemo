package planner

import (
	"fmt"
	"maps"
	"slices"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/plan"
)

// planImageLoads plans the loading of the images that the target does not have,
// once each, before the installations that need them.
func (p *planner) planImageLoads() {
	for _, nodeID := range slices.Sorted(maps.Keys(p.nodes)) {
		node := p.nodes[nodeID]
		if node.Kind != plan.KindInstallation {
			continue
		}
		missingImages := p.desiredInstallations[node.Name].MissingImages
		if node.Action == plan.ActionUninstall {
			missingImages = p.input.Uninstalls[node.Name].MissingImages
		}

		for _, targetImageName := range missingImages {
			loadError := p.input.LoadErrorsByMissingImage[targetImageName]
			if loadError != nil && node.Action == plan.ActionUninstall {
				p.problems = append(p.problems, errdefs.NewErrorDiagnostic(node.Name, loadError, "the installer image is no longer on the target and cannot be loaded again: %v", loadError).
					WithDetail(fmt.Sprintf("To uninstall %s, nemo needs the installer that installed it, %s. Restore the bundle at %s (%s), then try again.", node.Name, plan.ShortenImageDigest(targetImageName), node.Bundle.Address, node.Bundle.Digest)).
					WithRemedy(errdefs.Remedy{
						Code:         errdefs.RemedyRestoreInstaller,
						Installation: node.Name,
						Stack:        p.input.Stack,
					}))
				continue
			}
			if loadError != nil {
				p.problems = append(p.problems, errdefs.NewErrorDiagnostic(node.Name, loadError, "image %s cannot be loaded on the target: %v", plan.ShortenImageDigest(targetImageName), loadError))
				continue
			}

			loadNodeID := plan.LoadImageNodeID(targetImageName)
			p.nodes[loadNodeID] = &plan.Node{
				ID:     loadNodeID,
				Kind:   plan.KindImage,
				Name:   targetImageName,
				Action: plan.ActionLoad,
				Causes: []plan.Cause{{Code: plan.CauseMissing}},
			}
			node.DependsOn = append(node.DependsOn, loadNodeID)
		}
	}
}

// planImageRemovals plans the removal of the images that a down asks to remove, except
// those of an installation that stays.
func (p *planner) planImageRemovals() {
	isImageKept := map[string]bool{}
	for installationName, targetImageNames := range p.input.Images {
		if !p.isInstalledAfterPlan(installationName) {
			continue
		}
		for _, targetImageName := range targetImageNames {
			isImageKept[targetImageName] = true
		}
	}
	for installationName, targetImageNames := range p.input.Images {
		if !isRequested(p.input.Request, installationName) {
			continue
		}
		for _, targetImageName := range targetImageNames {
			if isImageKept[targetImageName] {
				continue
			}
			nodeID := plan.NodeID(plan.KindImage, targetImageName)
			p.nodes[nodeID] = &plan.Node{
				ID:     nodeID,
				Kind:   plan.KindImage,
				Name:   targetImageName,
				Action: plan.ActionRemove,
				Causes: []plan.Cause{{Code: plan.CauseRequested}},
			}
		}
	}
}
