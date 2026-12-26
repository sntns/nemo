package docker

import (
	"context"
	"fmt"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/client"
)

// ImageInspect describes an image that the Docker Engine has.
func (c *Client) ImageInspect(ctx context.Context, imageName string) (image.InspectResponse, error) {
	inspectResult, err := c.api.ImageInspect(ctx, imageName)
	if err != nil {
		return image.InspectResponse{}, fmt.Errorf("inspecting image %s: %w", imageName, err)
	}
	return inspectResult.InspectResponse, nil
}

// ImageEnsure pulls an image, unless it is already there and its pull_policy
// accepts it. registryAuth is the encoded login of its registry.
func (c *Client) ImageEnsure(ctx context.Context, imageName, pullPolicy, registryAuth string) error {
	switch pullPolicy {
	case "", types.PullPolicyMissing, types.PullPolicyIfNotPresent, types.PullPolicyNever:
		_, err := c.api.ImageInspect(ctx, imageName)
		if err == nil {
			return nil // the image is there
		}
		if !IsNotFound(err) {
			return fmt.Errorf("inspecting image %s: %w", imageName, err)
		}
		if pullPolicy == types.PullPolicyNever {
			return fmt.Errorf("image %s is not on the Docker host, and pull_policy is never", imageName)
		}
	}

	pullResponse, err := c.api.ImagePull(ctx, imageName, client.ImagePullOptions{RegistryAuth: registryAuth})
	if err != nil {
		return fmt.Errorf("pulling image %s: %w", imageName, err)
	}
	if err := pullResponse.Wait(ctx); err != nil {
		return fmt.Errorf("pulling image %s: %w", imageName, err)
	}
	return nil
}
