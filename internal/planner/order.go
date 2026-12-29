package planner

import (
	"cmp"
	"maps"
	"slices"

	"github.com/sntns/nemo/internal/graph"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/plan"
)

// orderUpNodes sets what each node of an up waits for:
//   - an install or an upgrade waits for its networks, its volumes and its
//     dependencies;
//   - an uninstall waits for every install and upgrade, unless it frees the name of
//     a service that one of them takes: that one waits for it instead;
//   - an uninstall waits for the uninstalls of what depends on it;
//   - a removal waits for all the rest.
func (p *planner) orderUpNodes() {
	var installNodeIDs []string
	var uninstallNodeIDs []string
	for _, nodeID := range slices.Sorted(maps.Keys(p.nodes)) {
		node := p.nodes[nodeID]
		if node.Kind != plan.KindInstallation {
			continue
		}
		if node.Action == plan.ActionUninstall {
			uninstallNodeIDs = append(uninstallNodeIDs, nodeID)
		} else {
			installNodeIDs = append(installNodeIDs, nodeID)
		}
	}

	// These uninstalls go before the installs, not after.
	uninstallsBeforeInstalls := map[string]bool{}
	for _, uninstallNodeID := range uninstallNodeIDs {
		freedServiceNames := p.input.Uninstalls[p.nodes[uninstallNodeID].Name].ServiceNames
		for _, installNodeID := range installNodeIDs {
			installNode := p.nodes[installNodeID]
			isServiceNameTaken := slices.ContainsFunc(p.desiredInstallations[installNode.Name].ServiceNames, func(serviceName string) bool {
				return slices.Contains(freedServiceNames, serviceName)
			})
			if isServiceNameTaken {
				p.addDependency(installNode, uninstallNodeID)
				p.markUninstallBeforeInstalls(uninstallNodeID, uninstallsBeforeInstalls)
			}
		}
	}

	for _, installNodeID := range installNodeIDs {
		installNode := p.nodes[installNodeID]
		desiredInstallation := p.desiredInstallations[installNode.Name]
		dependencyNames := slices.Collect(maps.Values(desiredInstallation.Dependencies))
		dependencyNames = slices.AppendSeq(dependencyNames, maps.Values(desiredInstallation.DependencySources))
		for _, dependencyName := range dependencyNames {
			dependencyNodeID := plan.NodeID(plan.KindInstallation, dependencyName)
			if slices.Contains(installNodeIDs, dependencyNodeID) {
				p.addDependency(installNode, dependencyNodeID)
			}
		}
		for objectNodeID := range desiredInstallation.ObjectIDs {
			p.addDependency(installNode, objectNodeID)
		}
	}

	for _, uninstallNodeID := range uninstallNodeIDs {
		uninstallNode := p.nodes[uninstallNodeID]
		if !uninstallsBeforeInstalls[uninstallNodeID] {
			for _, installNodeID := range installNodeIDs {
				p.addDependency(uninstallNode, installNodeID)
			}
		}
		for _, dependentNodeID := range p.listDependentUninstalls(uninstallNode.Name) {
			p.addDependency(uninstallNode, dependentNodeID)
		}
		// What depended on an installation that became external leaves it first.
		if uninstallNode.Causes[0].Code == plan.CauseBecameExternal {
			for _, desiredInstallation := range p.input.Desired {
				if slices.Contains(slices.Collect(maps.Values(desiredInstallation.Dependencies)), uninstallNode.Name) {
					p.addDependency(uninstallNode, plan.NodeID(plan.KindInstallation, desiredInstallation.Name))
				}
			}
		}
	}

	p.orderRemovals()
}

// orderDownNodes sets what each node of a down waits for: an uninstall waits for
// the uninstalls of what depends on it, and a removal for all the rest.
func (p *planner) orderDownNodes() {
	for _, node := range p.nodes {
		if node.Kind != plan.KindInstallation {
			continue
		}
		for _, dependentNodeID := range p.listDependentUninstalls(node.Name) {
			p.addDependency(node, dependentNodeID)
		}
	}

	p.orderRemovals()
}

// orderRemovals puts the removals after all the rest: no later command gives back
// a volume. It is the last step of the order, and sorts what each node waits for.
func (p *planner) orderRemovals() {
	// These nodes are not removals, and no node waits for them.
	isLastBeforeRemovals := map[string]bool{}
	for nodeID, node := range p.nodes {
		isLastBeforeRemovals[nodeID] = node.Action != plan.ActionRemove
	}
	for _, node := range p.nodes {
		for _, dependencyNodeID := range node.DependsOn {
			isLastBeforeRemovals[dependencyNodeID] = false
		}
	}
	for _, node := range p.nodes {
		if node.Action != plan.ActionRemove {
			continue
		}
		for nodeID, isLast := range isLastBeforeRemovals {
			if isLast {
				p.addDependency(node, nodeID)
			}
		}
	}
	for _, node := range p.nodes {
		slices.Sort(node.DependsOn)
	}
}

// addDependency has a node wait for another one, if the plan has it.
func (p *planner) addDependency(node *plan.Node, dependencyNodeID string) {
	_, isPlanned := p.nodes[dependencyNodeID]
	if !isPlanned || dependencyNodeID == node.ID || slices.Contains(node.DependsOn, dependencyNodeID) {
		return
	}
	node.DependsOn = append(node.DependsOn, dependencyNodeID)
}

// markUninstallBeforeInstalls adds an uninstall to those that go before the installs,
// with the uninstalls that it waits for.
func (p *planner) markUninstallBeforeInstalls(uninstallNodeID string, uninstallsBeforeInstalls map[string]bool) {
	if uninstallsBeforeInstalls[uninstallNodeID] {
		return
	}
	uninstallsBeforeInstalls[uninstallNodeID] = true
	for _, dependentNodeID := range p.listDependentUninstalls(p.nodes[uninstallNodeID].Name) {
		p.markUninstallBeforeInstalls(dependentNodeID, uninstallsBeforeInstalls)
	}
}

// listDependentUninstalls returns the uninstalls of what depends on an
// installation.
func (p *planner) listDependentUninstalls(installationName string) []string {
	var nodeIDs []string
	for dependentName, recordedInstallation := range p.recordedInstallations {
		nodeID := plan.NodeID(plan.KindInstallation, dependentName)
		node, isPlanned := p.nodes[nodeID]
		if !isPlanned || node.Action != plan.ActionUninstall {
			continue
		}
		if slices.Contains(slices.Collect(maps.Values(recordedInstallation.Dependencies)), installationName) {
			nodeIDs = append(nodeIDs, nodeID)
		}
	}
	return nodeIDs
}

// sortNodes returns the nodes in the order a person reads them: each after those
// that it waits for, then by kind and by name. The images are in the order in which the
// installations need them, those with the longest chain of nodes after them first, and
// are loaded in this order.
func (p *planner) sortNodes() []plan.Node {
	nodes := make([]plan.Node, 0, len(p.nodes))
	graphNodes := make([]graph.Node, 0, len(p.nodes))
	dependentIDs := map[string][]string{}
	for _, nodeID := range slices.Sorted(maps.Keys(p.nodes)) {
		node := p.nodes[nodeID]
		nodes = append(nodes, *node)
		graphNodes = append(graphNodes, graph.Node{ID: nodeID, DependsOn: node.DependsOn})
		for _, dependencyID := range node.DependsOn {
			dependentIDs[dependencyID] = append(dependentIDs[dependencyID], nodeID)
		}
	}
	reversedNodes := make([]graph.Node, 0, len(p.nodes))
	for _, node := range nodes {
		reversedNodes = append(reversedNodes, graph.Node{ID: node.ID, DependsOn: dependentIDs[node.ID]})
	}
	// chainLengths has the length of the longest chain of nodes after each node: its depth in
	// the graph where each node waits for those that wait for it.
	chainLengths := map[string]int{}
	depths, err := graph.ComputeDepths(graphNodes)
	if err == nil {
		chainLengths, err = graph.ComputeDepths(reversedNodes)
	}
	if err != nil {
		p.problems = append(p.problems, errdefs.NewErrorDiagnostic(p.input.Stack, errdefs.ErrPrecondition, "the plan is not valid: %v", err))
	}
	// neededAtDepths has the depth of the first node that needs each image.
	neededAtDepths := map[string]int{}
	for _, node := range nodes {
		for _, dependencyID := range node.DependsOn {
			neededAtDepth, isNeeded := neededAtDepths[dependencyID]
			if p.nodes[dependencyID].Kind == plan.KindImage && (!isNeeded || depths[node.ID] < neededAtDepth) {
				neededAtDepths[dependencyID] = depths[node.ID]
			}
		}
	}
	kinds := []plan.Kind{plan.KindNetwork, plan.KindVolume, plan.KindInstallation, plan.KindImage}
	slices.SortStableFunc(nodes, func(a, b plan.Node) int {
		return cmp.Or(
			cmp.Compare(depths[a.ID], depths[b.ID]),
			cmp.Compare(slices.Index(kinds, a.Kind), slices.Index(kinds, b.Kind)),
			cmp.Compare(neededAtDepths[a.ID], neededAtDepths[b.ID]),
			compareImageChains(a, b, chainLengths),
			cmp.Compare(a.Name, b.Name),
		)
	})
	return nodes
}

// compareImageChains puts first the image with the longest chain of nodes after it.
func compareImageChains(a, b plan.Node, chainLengths map[string]int) int {
	if a.Kind != plan.KindImage || b.Kind != plan.KindImage {
		return 0
	}
	return cmp.Compare(chainLengths[b.ID], chainLengths[a.ID])
}
