package orchestratortest

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/target"
)

type fakeNetwork struct {
	network target.Network
	id      string
	// stackName is empty for a network that the user created by hand.
	stackName string
	// installation is empty for a network that nemo created.
	installation string
}

// AddNetwork adds a network of a stack. If the stack is empty, it is a network
// that the user created by hand.
func (fake *FakeTarget) AddNetwork(stackName string, network target.Network) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.networks[network.Name] = fakeNetwork{
		network:   network,
		id:        fake.newID(),
		stackName: stackName,
	}
}

// AddInstallationNetwork adds a network, as if the installer of an installation
// had created it.
func (fake *FakeTarget) AddInstallationNetwork(stackName, installation string, network target.Network) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.networks[network.Name] = fakeNetwork{
		network:      network,
		id:           fake.newID(),
		stackName:    stackName,
		installation: installation,
	}
}

// AddNetworkWithID adds a network of a stack with a given ID.
func (fake *FakeTarget) AddNetworkWithID(stackName, id string, network target.Network) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.networks[network.Name] = fakeNetwork{
		network:   network,
		id:        id,
		stackName: stackName,
	}
}

// HasNetwork reports whether the target has a network of this name.
func (fake *FakeTarget) HasNetwork(networkName string) bool {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	_, exists := fake.networks[networkName]
	return exists
}

// DeleteNetwork removes a network, as if the user had removed it by hand. It
// removes it even if something uses it.
func (fake *FakeTarget) DeleteNetwork(networkName string) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	delete(fake.networks, networkName)
	delete(fake.networkAttachments, networkName)
}

// AttachToNetwork sets what uses a network. It replaces the former attachments.
func (fake *FakeTarget) AttachToNetwork(networkName string, attachments ...target.Attachment) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.networkAttachments[networkName] = attachments
}

// RefuseNetwork makes the target unable to create the network of this name, for
// this reason.
func (fake *FakeTarget) RefuseNetwork(networkName string, reason error) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.unsupportedNetworks[networkName] = reason
}

// DeployInstallation does what gill does with the network of the stack when it
// installs an installation: its service joins the network.
func (fake *FakeTarget) DeployInstallation(stackName, installation string) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	networkName := stackName + "_default"
	service := target.Attachment{
		Stack:        stackName,
		Installation: installation,
		Service:      installation,
	}
	fake.deployedServices[service] = true
	_, exists := fake.networks[networkName]
	if exists && !slices.Contains(fake.networkAttachments[networkName], service) {
		fake.networkAttachments[networkName] = append(fake.networkAttachments[networkName], service)
	}
}

// UninstallInstallation does what gill does with the network of the stack when it
// uninstalls an installation: its service leaves the network.
func (fake *FakeTarget) UninstallInstallation(stackName, installation string) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	networkName := stackName + "_default"
	service := target.Attachment{
		Stack:        stackName,
		Installation: installation,
		Service:      installation,
	}
	delete(fake.deployedServices, service)
	fake.networkAttachments[networkName] = slices.DeleteFunc(fake.networkAttachments[networkName], func(attachment target.Attachment) bool {
		return attachment == service
	})
}

// ListDetachedInstallations returns the installations that are deployed but
// whose service is not on the network of their stack.
func (fake *FakeTarget) ListDetachedInstallations() []string {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	var detachedInstallations []string
	for service := range fake.deployedServices {
		attachments := fake.networkAttachments[service.Stack+"_default"]
		if !slices.Contains(attachments, service) {
			detachedInstallations = append(detachedInstallations, service.Installation)
		}
	}
	slices.Sort(detachedInstallations)
	return detachedInstallations
}

// InspectNetworks implements orchestrator.NetworkManager.
func (fake *FakeOrchestrator) InspectNetworks(_ context.Context, networks []target.Network) ([]target.NetworkInspection, error) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	inspections := make([]target.NetworkInspection, len(networks))
	for i, network := range networks {
		inspections[i].UnsupportedError = fake.unsupportedNetworks[network.Name]
		inspections[i].Attachments = slices.Clone(fake.networkAttachments[network.Name])
		foundNetwork, exists := fake.networks[network.Name]
		if !exists {
			continue
		}
		inspections[i].Exists = true
		if foundNetwork.stackName == fake.stackName {
			inspections[i].OwnedByStack = true
			inspections[i].ID = foundNetwork.id
			inspections[i].Network = foundNetwork.network
		}
	}
	return inspections, nil
}

// ListNetworks implements orchestrator.NetworkManager.
func (fake *FakeOrchestrator) ListNetworks(context.Context) ([]target.NetworkSummary, error) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	var networks []target.NetworkSummary
	for _, networkName := range slices.Sorted(maps.Keys(fake.networks)) {
		if fake.networks[networkName].stackName != fake.stackName {
			continue
		}
		networks = append(networks, target.NetworkSummary{
			Name:         networkName,
			Installation: fake.networks[networkName].installation,
		})
	}
	return networks, nil
}

// CreateNetwork implements orchestrator.NetworkManager.
func (fake *FakeOrchestrator) CreateNetwork(_ context.Context, network target.Network) error {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	if network.Driver == UnknownDriver {
		return fmt.Errorf("network %s: no driver %s", network.Name, UnknownDriver)
	}
	if _, exists := fake.networks[network.Name]; exists {
		return fmt.Errorf("network %s: %w", network.Name, errdefs.ErrAlreadyExists)
	}
	network.Labels = maps.Clone(network.Labels)
	delete(network.Labels, labels.Stack)
	fake.networks[network.Name] = fakeNetwork{
		network:   network,
		id:        fake.newID(),
		stackName: fake.stackName,
	}
	fake.calls = append(fake.calls, "create network/"+network.Name)
	return nil
}

// RecreateNetwork implements orchestrator.NetworkManager.
func (fake *FakeOrchestrator) RecreateNetwork(_ context.Context, network target.Network) error {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	foundNetwork, exists := fake.networks[network.Name]
	if exists && foundNetwork.stackName != fake.stackName {
		return fmt.Errorf("network %s does not belong to stack %s: %w", network.Name, fake.stackName, errdefs.ErrPrecondition)
	}
	for _, attachment := range fake.networkAttachments[network.Name] {
		if attachment.Stack != fake.stackName {
			return fmt.Errorf("network %s has active endpoints (%s): %w", network.Name, attachment.Service, errdefs.ErrConflict)
		}
	}
	if network.Driver == UnknownDriver {
		return fmt.Errorf("network %s: no driver %s", network.Name, UnknownDriver)
	}
	fake.networks[network.Name] = fakeNetwork{
		network:   network,
		id:        fake.newID(),
		stackName: fake.stackName,
	}
	fake.calls = append(fake.calls, "recreate network/"+network.Name)
	return nil
}

// RemoveNetwork implements orchestrator.NetworkManager.
func (fake *FakeOrchestrator) RemoveNetwork(_ context.Context, networkName string) error {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	foundNetwork, exists := fake.networks[networkName]
	if exists && foundNetwork.stackName != fake.stackName {
		return fmt.Errorf("network %s does not belong to stack %s: %w", networkName, fake.stackName, errdefs.ErrPrecondition)
	}
	attachments := fake.networkAttachments[networkName]
	if len(attachments) > 0 {
		return fmt.Errorf("network %s has active endpoints (%s): %w", networkName, attachments[0].Service, errdefs.ErrConflict)
	}
	if exists {
		delete(fake.networks, networkName)
		fake.calls = append(fake.calls, "remove network/"+networkName)
	}
	return nil
}
