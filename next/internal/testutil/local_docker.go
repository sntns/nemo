// Package testutil has what the integration tests need on this machine: its Docker, which
// runs the containers of the tests, the images and the free ports.
package testutil

import (
	"context"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"

	"github.com/moby/moby/client"
	"github.com/moby/moby/client/pkg/jsonmessage"

	"github.com/sntns/nemo/next/internal/dockerhost"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/target"
)

// MaxContainerSeconds is how long a container of the tests lives at most. Tests that are
// killed leave it, and it then removes itself.
const MaxContainerSeconds = "1800"

// resolveLocalEndpoint finds the Docker that the docker command reaches, once: the tests then
// set DOCKER_HOST to a Docker of their own.
var resolveLocalEndpoint = sync.OnceValues(func() (target.Endpoint, error) {
	return dockerhost.ResolveEndpoint(target.Endpoint{})
})

// NewLocalDockerClient returns the client of the Docker that the docker command reaches. It
// has to be on this machine: the tests start containers there, and use ports of localhost.
func NewLocalDockerClient() (client.APIClient, error) {
	endpoint, err := resolveLocalEndpoint()
	if err != nil {
		return nil, err
	}
	if !isLocalAddress(endpoint.Host) {
		return nil, fmt.Errorf("the integration tests start containers on the Docker of this machine, but the docker command reaches %s: set DOCKER_HOST to its socket, such as unix:///var/run/docker.sock", endpoint.Host)
	}
	return dockerhost.NewClient(endpoint)
}

// isLocalAddress reports whether a Docker is on this machine. A TCP port of localhost may be
// a tunnel to another machine.
func isLocalAddress(address string) bool {
	return strings.HasPrefix(address, "unix://") || strings.HasPrefix(address, "npipe://")
}

// PullMissingImage pulls an image if the Docker does not have it.
func PullMissingImage(ctx context.Context, dockerClient client.APIClient, image string) error {
	_, err := dockerClient.ImageInspect(ctx, image)
	if err == nil {
		return nil
	}
	if !errdefs.IsNotFound(err) {
		return err
	}
	pullProgress, err := dockerClient.ImagePull(ctx, image, client.ImagePullOptions{})
	if err != nil {
		return fmt.Errorf("pulling %s: %w", image, err)
	}
	defer func() { _ = pullProgress.Close() }()
	if err := pullProgress.Wait(ctx); err != nil {
		return fmt.Errorf("pulling %s: %w", image, err)
	}
	return nil
}

// CopyImage gives an image of a Docker to another one.
func CopyImage(ctx context.Context, from, to client.APIClient, image string) error {
	savedImage, err := from.ImageSave(ctx, []string{image})
	if err != nil {
		return fmt.Errorf("saving %s: %w", image, err)
	}
	defer func() { _ = savedImage.Close() }()
	loadProgress, err := to.ImageLoad(ctx, savedImage)
	if err != nil {
		return fmt.Errorf("loading %s: %w", image, err)
	}
	defer func() { _ = loadProgress.Close() }()
	// Docker reports a load that fails in its messages.
	if err := jsonmessage.DisplayJSONMessagesStream(loadProgress, io.Discard, 0, false, nil); err != nil {
		return fmt.Errorf("loading %s: %w", image, err)
	}
	return nil
}

// FindFreePort returns a port of localhost that nothing uses.
func FindFreePort() (string, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	defer func() { _ = listener.Close() }()
	return strconv.Itoa(listener.Addr().(*net.TCPAddr).Port), nil
}
