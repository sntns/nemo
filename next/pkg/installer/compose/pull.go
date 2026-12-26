package compose

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/compose-spec/compose-go/v2/types"

	"github.com/sntns/nemo/next/pkg/docker"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/installer"
)

// pullImages pulls the images that Docker does not have. It also pulls the
// image of a service whose pull_policy is always, unless the image has a
// digest, which always means the same image. It returns the names of the images
// that have changed.
func (d *Deployer) pullImages(ctx context.Context, project *installer.Project) (map[string]bool, error) {
	updatedImages := map[string]bool{}
	for _, serviceName := range slices.Sorted(maps.Keys(project.Compose.Services)) {
		serviceConfig := project.Compose.Services[serviceName]

		isImagePresent := true
		existingImage, err := d.dockerClient.ImageInspect(ctx, serviceConfig.Image)
		if err != nil {
			if !docker.IsNotFound(err) {
				return nil, fmt.Errorf("services.%s: %w", serviceName, err)
			}
			isImagePresent = false
		}
		hasDigest := strings.Contains(serviceConfig.Image, "sha256:")
		if isImagePresent && (serviceConfig.PullPolicy != types.PullPolicyAlways || hasDigest) {
			continue
		}

		login, err := project.Logins.EncodeLogin(serviceConfig.Image)
		if err != nil {
			return nil, fmt.Errorf("services.%s: %w", serviceName, err)
		}
		resource := "image:" + serviceConfig.Image
		d.emitStep(resource, event.Working, "pulling")
		if err := d.dockerClient.ImageEnsure(ctx, serviceConfig.Image, serviceConfig.PullPolicy, login); err != nil {
			d.emitStep(resource, event.StatusFromError(err), err.Error())
			return nil, fmt.Errorf("services.%s: %w", serviceName, err)
		}
		pulledImage, err := d.dockerClient.ImageInspect(ctx, serviceConfig.Image)
		if err != nil {
			return nil, fmt.Errorf("services.%s: %w", serviceName, err)
		}
		if isImagePresent && pulledImage.ID == existingImage.ID {
			d.emitStep(resource, event.Unchanged, "")
			continue
		}
		if isImagePresent {
			updatedImages[serviceConfig.Image] = true
		}
		d.emitStep(resource, event.Done, "pulled")
	}
	return updatedImages, nil
}
