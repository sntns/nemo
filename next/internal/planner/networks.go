package planner

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/target"
)

// Network is a network of the stack, as the bundles declare it and as the target
// has it. If DeclaredBy is empty, no bundle declares it, and only its name is known.
type Network struct {
	target.Network
	// DeclaredBy are the installations whose bundles declare it.
	DeclaredBy []string
	Inspection target.NetworkInspection
	// UsedBy are the installations of the stack that have a service on it, and
	// OtherUsers what else is on it.
	UsedBy     []string
	OtherUsers []string
	// UsedByIgnored are those of UsedBy that the command does not name, when it
	// names some.
	UsedByIgnored []string
}

// MustKeepNetwork reports whether an up leaves a network as the target has it, and puts
// the services on it. It does in three cases:
//   - its declaration did not change;
//   - its declaration changed, but an installation that the command does not name is on
//     it;
//   - no bundle declares it: planNetworkRemovals says whether it is removed.
//
// It does not if the network is missing (the up creates it), if it does not belong to the
// stack (the up is refused), and if its declaration changed otherwise (the up recreates
// it).
func MustKeepNetwork(network Network) bool {
	if !network.Inspection.Exists || !network.Inspection.OwnedByStack {
		return false
	}
	isChanged := network.Inspection.Network.Hash != network.Hash
	return len(network.DeclaredBy) == 0 || !isChanged || len(network.UsedByIgnored) > 0
}

// planNetworks plans the networks that the bundles declare: those that are
// missing, and those whose declaration changed.
func (p *planner) planNetworks() {
	declaredBy := map[string][]string{}
	for _, network := range p.input.Networks {
		if len(network.DeclaredBy) == 0 {
			continue
		}
		nodeID := plan.NodeID(plan.KindNetwork, network.Name)
		firstInstallations, isDeclaredTwice := declaredBy[network.Name]
		if isDeclaredTwice {
			p.problems = append(p.problems, errdefs.NewErrorDiagnostic(nodeID, errdefs.ErrInvalid, "%s and %s declare this network with different settings", strings.Join(firstInstallations, ", "), strings.Join(network.DeclaredBy, ", ")))
			continue
		}
		declaredBy[network.Name] = network.DeclaredBy
		if network.Inspection.UnsupportedError != nil {
			p.problems = append(p.problems, errdefs.NewErrorDiagnostic(nodeID, network.Inspection.UnsupportedError, "%v", network.Inspection.UnsupportedError))
		}
		if network.Inspection.Exists && !network.Inspection.OwnedByStack {
			p.problems = append(p.problems, errdefs.NewErrorDiagnostic(nodeID, errdefs.ErrPrecondition, "this network already exists but does not belong to stack %s: remove it, or give another name to the network of the stack", p.input.Stack))
			continue
		}
		if MustKeepNetwork(network) {
			if network.Inspection.Network.Hash != network.Hash {
				p.warnings = append(p.warnings, errdefs.Diagnostic{
					Severity: errdefs.SeverityWarning,
					Subject:  nodeID,
					Summary:  fmt.Sprintf("the declaration changed (%s), but the network is not recreated, because %s uses it and is not named in this command. To recreate the network, run nemo up for the whole stack", describeNetworkChange(network), strings.Join(network.UsedByIgnored, ", ")),
				})
			}
			continue
		}

		node := plan.Node{
			ID:     nodeID,
			Kind:   plan.KindNetwork,
			Name:   network.Name,
			Action: plan.ActionCreate,
			Causes: []plan.Cause{{Code: plan.CauseMissing}},
			Object: &plan.Object{
				Kind:       plan.KindNetwork,
				Name:       network.Name,
				Hash:       network.Hash,
				Driver:     network.Driver,
				Internal:   network.Internal,
				Attachable: network.Attachable,
				EnableIPv4: network.EnableIPv4,
				EnableIPv6: network.EnableIPv6,
				IPAM:       network.IPAM,
				Options:    network.Options,
				Labels:     network.Labels,
				DeclaredBy: network.DeclaredBy,
			},
		}
		if network.Inspection.Exists {
			// As docker compose, nemo does not recreate a network that something outside
			// the stack uses.
			if len(network.OtherUsers) > 0 {
				p.problems = append(p.problems, errdefs.NewErrorDiagnostic(nodeID, errdefs.ErrPrecondition, "the declaration changed (%s), but the network cannot be recreated because it is used by %s", describeNetworkChange(network), strings.Join(network.OtherUsers, ", ")).
					WithDetail("Disconnect them from the network, then try again."))
				continue
			}
			node.Action = plan.ActionRecreate
			node.Causes = []plan.Cause{{Code: plan.CauseDeclarationChanged}}
		}
		p.nodes[nodeID] = &node
	}
}

// describeNetworkChange says what differs between a network as it is and as it
// is declared.
func describeNetworkChange(network Network) string {
	formerNetwork := network.Inspection.Network
	var changes []string
	if formerNetwork.Driver != network.Driver {
		changes = append(changes, fmt.Sprintf("driver %q, now %q", formerNetwork.Driver, network.Driver))
	}
	if formerNetwork.Internal != network.Internal {
		changes = append(changes, fmt.Sprintf(`internal "%t", now "%t"`, formerNetwork.Internal, network.Internal))
	}
	if formerNetwork.Attachable != network.Attachable {
		changes = append(changes, fmt.Sprintf(`attachable "%t", now "%t"`, formerNetwork.Attachable, network.Attachable))
	}
	if formatOptionalBool(formerNetwork.EnableIPv4) != formatOptionalBool(network.EnableIPv4) {
		changes = append(changes, fmt.Sprintf("enable_ipv4 %q, now %q", formatOptionalBool(formerNetwork.EnableIPv4), formatOptionalBool(network.EnableIPv4)))
	}
	if formatOptionalBool(formerNetwork.EnableIPv6) != formatOptionalBool(network.EnableIPv6) {
		changes = append(changes, fmt.Sprintf("enable_ipv6 %q, now %q", formatOptionalBool(formerNetwork.EnableIPv6), formatOptionalBool(network.EnableIPv6)))
	}
	if !formerNetwork.IPAM.Equal(network.IPAM) {
		changes = append(changes, "ipam")
	}
	options := slices.Collect(maps.Keys(formerNetwork.Options))
	options = slices.AppendSeq(options, maps.Keys(network.Options))
	slices.Sort(options)
	for _, option := range slices.Compact(options) {
		if formerNetwork.Options[option] != network.Options[option] {
			changes = append(changes, fmt.Sprintf("option %s %q, now %q", option, formerNetwork.Options[option], network.Options[option]))
		}
	}
	labelNames := slices.Collect(maps.Keys(formerNetwork.Labels))
	labelNames = slices.AppendSeq(labelNames, maps.Keys(network.Labels))
	slices.Sort(labelNames)
	for _, labelName := range slices.Compact(labelNames) {
		if formerNetwork.Labels[labelName] != network.Labels[labelName] {
			changes = append(changes, fmt.Sprintf("label %s %q, now %q", labelName, formerNetwork.Labels[labelName], network.Labels[labelName]))
		}
	}
	if len(changes) == 0 {
		return "other settings"
	}
	return strings.Join(changes, "; ")
}

// formatOptionalBool returns an empty text for a setting that Docker chooses.
func formatOptionalBool(value *bool) string {
	if value == nil {
		return ""
	}
	return strconv.FormatBool(*value)
}

// planNetworkRemovals plans the removal of the networks of the stack that no
// bundle declares, and that nothing is on once the plan ran.
func (p *planner) planNetworkRemovals() {
	for _, network := range p.input.Networks {
		if !network.Inspection.Exists || !network.Inspection.OwnedByStack || len(network.DeclaredBy) > 0 {
			continue
		}
		nodeID := plan.NodeID(plan.KindNetwork, network.Name)

		isUsed := false
		for _, installationName := range network.UsedBy {
			node, isPlanned := p.nodes[plan.NodeID(plan.KindInstallation, installationName)]
			if !isPlanned || node.Action != plan.ActionUninstall {
				isUsed = true
			}
		}
		// The last run of an installation may have put it on the network. If this plan
		// takes it off, its service may still be there for a moment: the next plan
		// removes the network.
		for installationName, recordedInstallation := range p.recordedInstallations {
			_, wasUsed := recordedInstallation.Inputs.ObjectIDs[nodeID]
			if wasUsed && p.isInstalledAfterPlan(installationName) {
				isUsed = true
			}
		}
		if isUsed {
			continue
		}
		// As docker compose, nemo leaves a network that something outside the stack uses.
		if len(network.OtherUsers) > 0 {
			p.warnings = append(p.warnings, errdefs.Diagnostic{
				Severity: errdefs.SeverityWarning,
				Subject:  nodeID,
				Summary:  fmt.Sprintf("the stack does not need this network any more, but it is not removed because it is used by %s", strings.Join(network.OtherUsers, ", ")),
			})
			continue
		}

		p.nodes[nodeID] = &plan.Node{
			ID:     nodeID,
			Kind:   plan.KindNetwork,
			Name:   network.Name,
			Action: plan.ActionRemove,
			Causes: []plan.Cause{{Code: plan.CauseUnused}},
			Object: &plan.Object{
				Kind: plan.KindNetwork,
				Name: network.Name,
			},
		}
	}
}
