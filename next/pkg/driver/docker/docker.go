// Package docker runs an installer as a container on the Docker of the target.
// It copies the inputs into the container before the start, and the outputs out
// of it after the end.
package docker

import (
	"fmt"
	"sync"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/internal/dockerhost"
	"github.com/sntns/nemo/next/pkg/docker"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/plugin"
	"github.com/sntns/nemo/next/pkg/target"
)

// Name is the driver's name in a manifest.
const Name = "docker"

var _ driver.Driver = (*Driver)(nil)

// Driver runs installers as containers.
type Driver struct {
	endpoint target.Endpoint
	keychain authn.Keychain
	events   event.Sink

	mu           sync.Mutex
	dockerClient *docker.Client
}

// Open returns the driver of a manifest. It connects to Docker at the first
// call that needs it.
func Open(config plugin.Config) (driver.Driver, error) {
	// The driver has no settings: any key is refused.
	if err := config.Settings.Decode(&struct{}{}); err != nil {
		return nil, err
	}
	return &Driver{
		endpoint: config.Endpoint,
		keychain: config.Keychain,
		events:   config.Events,
	}, nil
}

// New returns a driver that uses the given Docker client.
func New(endpoint target.Endpoint, apiClient client.APIClient) *Driver {
	return &Driver{
		endpoint:     endpoint,
		keychain:     dockerhost.NewKeychain(),
		events:       event.Discard,
		dockerClient: docker.New(apiClient),
	}
}

// Capabilities reports that the installers run on the Docker of the target.
func (d *Driver) Capabilities() driver.Capabilities {
	return driver.Capabilities{}
}

// Close closes the connection to Docker, if there is one.
func (d *Driver) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.dockerClient == nil {
		return nil
	}
	return d.dockerClient.Close()
}

// connect returns the client of the Docker. It creates the client at the first
// call.
func (d *Driver) connect() (*docker.Client, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.dockerClient != nil {
		return d.dockerClient, nil
	}
	apiClient, err := dockerhost.NewClient(d.endpoint)
	if err != nil {
		return nil, fmt.Errorf("cannot connect to the Docker of the target: %w", err)
	}
	d.dockerClient = docker.New(apiClient)
	return d.dockerClient, nil
}
