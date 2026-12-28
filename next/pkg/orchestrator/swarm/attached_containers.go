package swarm

import (
	"context"

	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/target"
)

// shortContainerIDLength is how much of the ID of a container docker ps shows.
const shortContainerIDLength = 12

// attachedContainer is a container that was put on a network of the Swarm by hand, as
// docker run --network does if the network is attachable.
type attachedContainer struct {
	networkID   string
	description string
}

// listAttachedContainers returns the containers that were put by hand on the networks
// of the Swarm, on any node. Swarm runs a task for each one. A container that is
// stopped has no task, and nothing on the manager tells that it exists.
func (cluster *Orchestrator) listAttachedContainers(ctx context.Context) ([]attachedContainer, error) {
	tasks, err := cluster.listSwarmTasks(ctx, client.Filters{}.Add("runtime", "attachment").Add("desired-state", "running"))
	if err != nil {
		return nil, err
	}
	if len(tasks) == 0 {
		return nil, nil
	}
	swarmNodes, err := cluster.listSwarmNodes(ctx)
	if err != nil {
		return nil, err
	}

	var attachedContainers []attachedContainer
	for _, task := range tasks {
		containerID := ""
		if task.Spec.NetworkAttachmentSpec != nil {
			containerID = task.Spec.NetworkAttachmentSpec.ContainerID
		}
		if len(containerID) > shortContainerIDLength {
			containerID = containerID[:shortContainerIDLength]
		}
		for _, attachment := range task.Spec.Networks {
			attachedContainers = append(attachedContainers, attachedContainer{
				networkID:   attachment.Target,
				description: "container " + containerID + " on node " + swarmNodes[task.NodeID].Description.Hostname,
			})
		}
	}
	return attachedContainers, nil
}

// checkNetworkSupported returns an error for a setting that Swarm does not have. A network
// of Swarm always has IPv4. Swarm accepts enable_ipv6 and aux_addresses without an error,
// but the services on an IPv6 network never start, and the reserved addresses are lost.
func checkNetworkSupported(declaredNetwork target.Network) error {
	if declaredNetwork.EnableIPv4 != nil {
		return errdefs.Errorf(errdefs.ErrUnsupported, "enable_ipv4 is not supported by Swarm")
	}
	if declaredNetwork.EnableIPv6 != nil {
		return errdefs.Errorf(errdefs.ErrUnsupported, "enable_ipv6 is not supported by Swarm")
	}
	for _, pool := range declaredNetwork.IPAM.Pools {
		if !pool.Subnet.IsValid() {
			return errdefs.Errorf(errdefs.ErrUnsupported, "ipam.config without a subnet is not supported by Swarm")
		}
		if len(pool.AuxiliaryAddresses) > 0 {
			return errdefs.Errorf(errdefs.ErrUnsupported, "aux_addresses is not supported by Swarm")
		}
	}
	return nil
}
