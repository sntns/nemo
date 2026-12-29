// Package orchestratortest has the test suite that every orchestrator must
// pass, and a target in memory for the tests of the engine.
package orchestratortest

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/sntns/nemo/pkg/orchestrator"
	"github.com/sntns/nemo/pkg/plugin"
	"github.com/sntns/nemo/pkg/target"
)

// UnknownDriver is a network driver that no target has.
const UnknownDriver = "no-such-driver"

// FakeTarget is a target in memory. OpenStack returns the orchestrator of a
// stack on it.
type FakeTarget struct {
	mutex        sync.Mutex
	identity     target.Identity
	capabilities target.Capabilities
	// calls has the calls that changed the target, in order.
	calls []string

	networks map[string]fakeNetwork
	volumes  map[string]fakeVolume
	// createdCount gives a new number to the ID of each network and volume.
	createdCount        int
	networkAttachments  map[string][]target.Attachment
	unsupportedNetworks map[string]error
	deployedServices    map[target.Attachment]bool

	services []fakeService

	machine target.Machine
	// images has the images of the target, by the name that they have in a bundle.
	images           map[string]fakeImage
	imageAttachments map[string][]target.Attachment
	// isLegacyImageStore is true if the target names a loaded image by the
	// digest of its config, as the older image store of Docker does.
	isLegacyImageStore bool
	loadMutex          sync.Mutex
}

// FakeOrchestrator is the orchestrator of one stack on a FakeTarget. It
// implements all the interfaces of the package orchestrator.
type FakeOrchestrator struct {
	*FakeTarget
	stackName string
	endpoint  target.Endpoint
}

var (
	_ orchestrator.Orchestrator   = (*FakeOrchestrator)(nil)
	_ orchestrator.AddressReader  = (*FakeOrchestrator)(nil)
	_ orchestrator.NetworkManager = (*FakeOrchestrator)(nil)
	_ orchestrator.VolumeManager  = (*FakeOrchestrator)(nil)
	_ orchestrator.ServiceReader  = (*FakeOrchestrator)(nil)
	_ orchestrator.ImageRemover   = (*FakeOrchestrator)(nil)
	_ orchestrator.ImageLoader    = (*FakeOrchestrator)(nil)
)

// NewFakeTarget returns an empty target that can do everything.
func NewFakeTarget(identity target.Identity) *FakeTarget {
	return &FakeTarget{
		identity:            identity,
		capabilities:        target.Capabilities{HasDocker: true},
		networks:            map[string]fakeNetwork{},
		volumes:             map[string]fakeVolume{},
		networkAttachments:  map[string][]target.Attachment{},
		unsupportedNetworks: map[string]error{},
		deployedServices:    map[target.Attachment]bool{},
		machine:             target.Machine{Platform: "linux/arm64"},
		images:              map[string]fakeImage{},
		imageAttachments:    map[string][]target.Attachment{},
	}
}

// Open opens the fake for the stack of a manifest.
func (fake *FakeTarget) Open(config plugin.Config) (orchestrator.Orchestrator, error) {
	openedOrchestrator := fake.OpenStack(config.Stack)
	openedOrchestrator.endpoint = config.Endpoint
	return openedOrchestrator, nil
}

// OpenStack opens the fake for a stack.
func (fake *FakeTarget) OpenStack(stackName string) *FakeOrchestrator {
	return &FakeOrchestrator{FakeTarget: fake, stackName: stackName}
}

// WithoutOptionalInterfaces hides the optional interfaces of an orchestrator: it then
// only is an orchestrator.Orchestrator, as that of a Kubernetes cluster.
func WithoutOptionalInterfaces(openedOrchestrator orchestrator.Orchestrator) orchestrator.Orchestrator {
	return struct{ orchestrator.Orchestrator }{openedOrchestrator}
}

// SetCapabilities sets what Capabilities returns.
func (fake *FakeTarget) SetCapabilities(capabilities target.Capabilities) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.capabilities = capabilities
}

// Capabilities returns the value given to SetCapabilities. By default, the
// target has a Docker.
func (fake *FakeTarget) Capabilities() target.Capabilities {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	return fake.capabilities
}

// GetIdentity returns the identity given to NewFakeTarget.
func (fake *FakeTarget) GetIdentity(context.Context) (target.Identity, error) {
	return fake.identity, nil
}

// ReadAddress returns the address of the manifest, if any.
func (fake *FakeOrchestrator) ReadAddress() (target.Address, error) {
	return target.Address{Host: fake.endpoint.Host, Context: fake.endpoint.Context}, nil
}

// GetAccess returns the socket of a Docker.
func (fake *FakeTarget) GetAccess(context.Context) (target.Access, error) {
	return target.Access{
		Environment: map[string]string{"DOCKER_HOST": "unix:///var/run/docker.sock"},
		Socket:      "/var/run/docker.sock",
	}, nil
}

// Close does nothing.
func (fake *FakeTarget) Close() error { return nil }

// Calls returns the calls that changed the target, in order.
func (fake *FakeTarget) Calls() []string {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	return slices.Clone(fake.calls)
}

// RemovedVolumes returns the volumes that a call removed, sorted by name.
func (fake *FakeTarget) RemovedVolumes() []string {
	var removedVolumes []string
	for _, call := range fake.Calls() {
		volumeName, ok := strings.CutPrefix(call, "remove volume/")
		if ok {
			removedVolumes = append(removedVolumes, volumeName)
		}
	}
	slices.Sort(removedVolumes)
	return removedVolumes
}

// RemovedImages returns the images that a call removed, sorted by name.
func (fake *FakeTarget) RemovedImages() []string {
	var removedImages []string
	for _, call := range fake.Calls() {
		imageName, ok := strings.CutPrefix(call, "remove image/")
		if ok {
			removedImages = append(removedImages, imageName)
		}
	}
	slices.Sort(removedImages)
	return removedImages
}

// newID returns the ID of a new network or volume.
func (fake *FakeTarget) newID() string {
	fake.createdCount++
	return fmt.Sprintf("id-%d", fake.createdCount)
}
