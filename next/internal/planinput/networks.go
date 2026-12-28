package planinput

import (
	"context"
	"slices"

	"github.com/sntns/nemo/next/internal/planner"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/target"
)

// addDeclaredNetworks adds the networks that the bundle of an installation
// declares. One declared the same way twice is one network of two installations.
func addDeclaredNetworks(networks []planner.Network, installation string, declaredNetworks []target.Network) []planner.Network {
	for _, declaredNetwork := range declaredNetworks {
		index := slices.IndexFunc(networks, func(network planner.Network) bool {
			return network.Name == declaredNetwork.Name && network.Hash == declaredNetwork.Hash
		})
		if index < 0 {
			index = len(networks)
			networks = append(networks, planner.Network{Network: declaredNetwork})
		}
		networks[index].DeclaredBy = append(networks[index].DeclaredBy, installation)
	}
	return networks
}

// inspectUpNetworks asks the target for the networks that are declared, and for the
// stack's others. It says of each network which installations are on it, and of each
// installation which networks it is to be on.
func (b Builder) inspectUpNetworks(ctx context.Context, input *planner.Input, handedOverNetworks []string) error {
	stackNetworks, err := b.NetworkManager.ListNetworks(ctx)
	if err != nil {
		return err
	}
	for _, stackNetwork := range stackNetworks {
		isDeclared := slices.ContainsFunc(input.Networks, func(network planner.Network) bool {
			return network.Name == stackNetwork.Name
		})
		isHandedOver := slices.Contains(handedOverNetworks, stackNetwork.Name)
		// A network that an installer created is removed by the uninstall of its
		// installation.
		if stackNetwork.Installation == "" && !isDeclared && !isHandedOver {
			input.Networks = append(input.Networks, planner.Network{Network: target.Network{Name: stackNetwork.Name}})
		}
	}
	networks := make([]target.Network, len(input.Networks))
	for i, network := range input.Networks {
		networks[i] = network.Network
	}
	inspections, err := b.NetworkManager.InspectNetworks(ctx, networks)
	if err != nil {
		return err
	}

	for i := range input.Networks {
		network := &input.Networks[i]
		slices.Sort(network.DeclaredBy)
		network.Inspection = inspections[i]
		for _, attachment := range network.Inspection.Attachments {
			switch attachment.Stack {
			case b.Manifest.Name:
				network.UsedBy = append(network.UsedBy, attachment.Installation)
			case "":
				network.OtherUsers = append(network.OtherUsers, attachment.Service)
			default:
				network.OtherUsers = append(network.OtherUsers, attachment.Service+" of stack "+attachment.Stack)
			}
		}
		if len(input.Installations) > 0 {
			for _, installationName := range network.UsedBy {
				if !slices.Contains(input.Installations, installationName) {
					network.UsedByIgnored = append(network.UsedByIgnored, installationName)
				}
			}
		}

		for j := range input.Desired {
			desiredInstallation := &input.Desired[j]
			if !slices.Contains(network.DeclaredBy, desiredInstallation.Name) {
				continue
			}
			if desiredInstallation.ObjectIDs == nil {
				desiredInstallation.ObjectIDs = map[string]string{}
			}
			networkID := "" // the plan creates it
			if planner.MustKeepNetwork(*network) {
				networkID = network.Inspection.ID
			}
			desiredInstallation.ObjectIDs[plan.NodeID(plan.KindNetwork, network.Name)] = networkID
		}
	}
	return nil
}

// inspectDownNetworks asks the target for the networks of the stack, and says of
// each one which installations are on it.
func (b Builder) inspectDownNetworks(ctx context.Context, input *planner.Input, handedOverNetworks []string) error {
	stackNetworks, err := b.NetworkManager.ListNetworks(ctx)
	if err != nil {
		return err
	}
	var networks []target.Network
	for _, stackNetwork := range stackNetworks {
		// Docker may have two networks of the same name.
		isListed := slices.ContainsFunc(networks, func(network target.Network) bool {
			return network.Name == stackNetwork.Name
		})
		isHandedOver := slices.Contains(handedOverNetworks, stackNetwork.Name)
		// A network that an installer created is removed by the uninstall of its
		// installation.
		if stackNetwork.Installation == "" && !isListed && !isHandedOver {
			networks = append(networks, target.Network{Name: stackNetwork.Name})
		}
	}
	inspections, err := b.NetworkManager.InspectNetworks(ctx, networks)
	if err != nil {
		return err
	}

	for i, inspection := range inspections {
		network := planner.Network{
			Network:    networks[i],
			Inspection: inspection,
		}
		for _, attachment := range inspection.Attachments {
			switch attachment.Stack {
			case b.Manifest.Name:
				network.UsedBy = append(network.UsedBy, attachment.Installation)
			case "":
				network.OtherUsers = append(network.OtherUsers, attachment.Service)
			default:
				network.OtherUsers = append(network.OtherUsers, attachment.Service+" of stack "+attachment.Stack)
			}
		}
		input.Networks = append(input.Networks, network)
	}
	return nil
}
