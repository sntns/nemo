package compose

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/target"
)

// ListNetworks returns the networks that have the label of the stack, sorted by
// name.
func (compose *Orchestrator) ListNetworks(ctx context.Context) ([]target.NetworkSummary, error) {
	dockerClient, err := compose.connect()
	if err != nil {
		return nil, err
	}
	foundNetworks, err := dockerClient.NetworkList(ctx, compose.stackLabelFilter())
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

// ListVolumes returns the volumes that have the label of the stack, sorted by
// name.
func (compose *Orchestrator) ListVolumes(ctx context.Context) ([]target.VolumeSummary, error) {
	dockerClient, err := compose.connect()
	if err != nil {
		return nil, err
	}
	foundVolumes, err := dockerClient.API().VolumeList(ctx, client.VolumeListOptions{Filters: compose.stackLabelFilter()})
	if err != nil {
		return nil, fmt.Errorf("listing volumes: %w", err)
	}
	var volumes []target.VolumeSummary
	for _, foundVolume := range foundVolumes.Items {
		volumes = append(volumes, target.VolumeSummary{
			Name:         foundVolume.Name,
			Installation: foundVolume.Labels[labels.Installation],
		})
	}
	slices.SortFunc(volumes, func(a, b target.VolumeSummary) int { return cmp.Compare(a.Name, b.Name) })
	return volumes, nil
}
