package swarm

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/sntns/nemo/next/pkg/contract"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/target"
)

// ListNetworks returns the networks that have the label of the stack, sorted by
// name.
func (cluster *Orchestrator) ListNetworks(ctx context.Context) ([]target.NetworkSummary, error) {
	dockerClient, err := cluster.connect()
	if err != nil {
		return nil, err
	}
	foundNetworks, err := dockerClient.NetworkList(ctx, cluster.stackLabelFilter())
	if err != nil {
		return nil, err
	}
	var networks []target.NetworkSummary
	for _, foundNetwork := range foundNetworks {
		networks = append(networks, target.NetworkSummary{
			Name:         foundNetwork.Name,
			Installation: foundNetwork.Labels[labels.Installation],
		})
	}
	slices.SortFunc(networks, func(a, b target.NetworkSummary) int { return cmp.Compare(a.Name, b.Name) })
	return networks, nil
}

// ListVolumes returns the volumes that have the label of the stack on any node,
// sorted by name.
func (cluster *Orchestrator) ListVolumes(ctx context.Context) ([]target.VolumeSummary, error) {
	// Listing is for no node of the plan.
	planNodeID := ""
	responses, unavailableNodes, err := cluster.runNodeCommand(ctx, planNodeID, []string{contract.NodeListVolumesCommand, cluster.stackName})
	if err != nil {
		return nil, err
	}
	installations := map[string]string{}
	for _, response := range responses {
		if response.ErrorCode != "" {
			return nil, fmt.Errorf("listing the volumes of node %s: %s", response.hostname, response.Error)
		}
		for volumeName, installation := range response.Volumes {
			// A volume that nemo created on the manager has no installation. On
			// the other nodes, Swarm creates it with the labels of the service
			// that mounts it, so it seems to belong to the installation of that
			// service. An empty installation on one node is the right answer.
			knownInstallation, isKnown := installations[volumeName]
			if isKnown && knownInstallation == "" {
				continue
			}
			installations[volumeName] = installation
		}
	}
	for _, unavailable := range unavailableNodes {
		cluster.events.Emit(event.Event{
			Kind: event.Warning,
			Text: fmt.Sprintf("node %s does not accept tasks now, so its volumes are not listed", unavailable.hostname),
		})
	}
	var volumes []target.VolumeSummary
	for _, volumeName := range slices.Sorted(maps.Keys(installations)) {
		volumes = append(volumes, target.VolumeSummary{
			Name:         volumeName,
			Installation: installations[volumeName],
		})
	}
	return volumes, nil
}
