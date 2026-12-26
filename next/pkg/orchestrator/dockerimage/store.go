// Package dockerimage finds, loads and removes the images of one Docker. The
// orchestrators use it for their target, and gill uses it on each node of a
// Swarm.
package dockerimage

import (
	"context"
	"fmt"
	"sync"

	"github.com/containerd/platforms"
	"github.com/moby/moby/client"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/sntns/nemo/next/pkg/docker"
)

// Store gives access to the images of a Docker.
//
// A Docker keeps its images in one of two stores. The containerd store knows a
// loaded image by the digest that the bundle has: name@digest. The older store
// knows that digest only for an image that it pulled. It names a loaded image by
// an ID, which is the digest of its config.
//
// nemo uses these names, and not a tag, because they always mean the same
// content, and because Swarm does not ask a registry for them.
type Store struct {
	dockerClient *docker.Client
	// contentLocks has one lock for each content being loaded. The key is the
	// digest of the config of the image.
	contentLocks sync.Map
}

// NewStore returns the store of the Docker that the client reaches. Loads at the
// same time must share one Store, which has their locks.
func NewStore(dockerClient *docker.Client) *Store {
	return &Store{dockerClient: dockerClient}
}

// GetPlatform returns the platform of the images that this Docker runs, such as
// linux/arm64.
func (store *Store) GetPlatform(ctx context.Context) (string, error) {
	version, err := store.dockerClient.API().ServerVersion(ctx, client.ServerVersionOptions{})
	if err != nil {
		return "", fmt.Errorf("reading the platform of Docker: %w", err)
	}
	platform := platforms.Normalize(ocispec.Platform{
		OS:           version.Os,
		Architecture: version.Arch,
	})
	return platforms.Format(platform), nil
}
