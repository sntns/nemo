package swarm

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/docker"
	"github.com/sntns/nemo/next/pkg/labels"
)

// Swarm itself changes a service, for example to give it an address. It then refuses
// an update that was made from the former version of the service, with
// outdatedVersionMessage. nemo reads the service again and repeats the update.
const (
	serviceUpdateAttempts  = 10
	outdatedVersionMessage = "out of sequence"
)

// impossibleConstraint is a placement constraint that no node satisfies.
const impossibleConstraint = "node.id==none"

// findServicesOnNetwork returns the services whose specification names a network.
func findServicesOnNetwork(services []swarm.Service, networkID string) []swarm.Service {
	var servicesOnNetwork []swarm.Service
	for _, service := range services {
		for _, attachment := range service.Spec.TaskTemplate.Networks {
			if attachment.Target == networkID {
				servicesOnNetwork = append(servicesOnNetwork, service)
				break
			}
		}
	}
	return servicesOnNetwork
}

// stopService updates a service so that it runs no task. It also removes the
// hash of the service: if nemo is killed before it restores the service, gill
// sees that the service has to be updated. It does nothing if the service does
// not exist any more.
func (cluster *Orchestrator) stopService(ctx context.Context, serviceID string) error {
	dockerClient, err := cluster.connect()
	if err != nil {
		return err
	}
	var updateError error
	for range serviceUpdateAttempts {
		currentService, err := dockerClient.API().ServiceInspect(ctx, serviceID, client.ServiceInspectOptions{})
		if docker.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}

		spec := currentService.Service.Spec
		delete(spec.Labels, labels.Hash)
		noReplica := uint64(0)
		switch {
		case spec.Mode.Replicated != nil:
			spec.Mode.Replicated.Replicas = &noReplica
		case spec.Mode.ReplicatedJob != nil:
			spec.Mode.ReplicatedJob.MaxConcurrent = &noReplica
			spec.Mode.ReplicatedJob.TotalCompletions = &noReplica
		default:
			// A global service, or a global job, has no number of replicas.
			if spec.TaskTemplate.Placement == nil {
				spec.TaskTemplate.Placement = &swarm.Placement{}
			}
			spec.TaskTemplate.Placement.Constraints = append(spec.TaskTemplate.Placement.Constraints, impossibleConstraint)
		}

		_, updateError = dockerClient.API().ServiceUpdate(ctx, serviceID, client.ServiceUpdateOptions{
			Version: currentService.Service.Version,
			Spec:    spec,
		})
		if updateError == nil {
			return nil
		}
		if !strings.Contains(updateError.Error(), outdatedVersionMessage) {
			return updateError
		}
	}
	return updateError
}

// disconnectServiceFromNetwork takes a network out of the specification of a service.
// It does nothing if the service does not exist any more.
func (cluster *Orchestrator) disconnectServiceFromNetwork(ctx context.Context, serviceID, networkID string) error {
	dockerClient, err := cluster.connect()
	if err != nil {
		return err
	}
	var updateError error
	for range serviceUpdateAttempts {
		currentService, err := dockerClient.API().ServiceInspect(ctx, serviceID, client.ServiceInspectOptions{})
		if docker.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}

		spec := currentService.Service.Spec
		var otherNetworks []swarm.NetworkAttachmentConfig
		for _, attachment := range spec.TaskTemplate.Networks {
			if attachment.Target != networkID {
				otherNetworks = append(otherNetworks, attachment)
			}
		}
		spec.TaskTemplate.Networks = otherNetworks

		_, updateError = dockerClient.API().ServiceUpdate(ctx, serviceID, client.ServiceUpdateOptions{
			Version: currentService.Service.Version,
			Spec:    spec,
		})
		if updateError == nil {
			return nil
		}
		if !strings.Contains(updateError.Error(), outdatedVersionMessage) {
			return updateError
		}
	}
	return updateError
}

// reconnectServices gives services back the specification that they had before
// stopService and disconnectServiceFromNetwork, so that they start on the network.
// currentNetworkID takes the place of formerNetworkID in this specification. The two
// are the same if the former network is still there.
func (cluster *Orchestrator) reconnectServices(ctx context.Context, networkName, formerNetworkID, currentNetworkID string, formerServices []swarm.Service) error {
	var reconnectErrors []error
	for _, formerService := range formerServices {
		spec := formerService.Spec
		spec.TaskTemplate.Networks = nil
		for _, attachment := range formerService.Spec.TaskTemplate.Networks {
			if attachment.Target == formerNetworkID {
				attachment.Target = currentNetworkID
			}
			spec.TaskTemplate.Networks = append(spec.TaskTemplate.Networks, attachment)
		}
		if err := cluster.replaceServiceSpec(ctx, formerService.ID, spec); err != nil {
			reconnectErrors = append(reconnectErrors, fmt.Errorf("reconnecting %s to network %s: %w", formerService.Spec.Name, networkName, err))
		}
	}
	return errors.Join(reconnectErrors...)
}

// replaceServiceSpec gives a service another specification. It does nothing if the
// service does not exist any more.
func (cluster *Orchestrator) replaceServiceSpec(ctx context.Context, serviceID string, spec swarm.ServiceSpec) error {
	dockerClient, err := cluster.connect()
	if err != nil {
		return err
	}
	var updateError error
	for range serviceUpdateAttempts {
		currentService, err := dockerClient.API().ServiceInspect(ctx, serviceID, client.ServiceInspectOptions{})
		if docker.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		_, updateError = dockerClient.API().ServiceUpdate(ctx, serviceID, client.ServiceUpdateOptions{
			Version: currentService.Service.Version,
			Spec:    spec,
		})
		if updateError == nil {
			return nil
		}
		if !strings.Contains(updateError.Error(), outdatedVersionMessage) {
			return updateError
		}
	}
	return updateError
}
