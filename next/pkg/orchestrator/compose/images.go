package compose

import (
	"context"

	"github.com/sntns/nemo/next/pkg/target"
)

// GetMachine describes the machine of the Docker. There is no other machine.
func (compose *Orchestrator) GetMachine(ctx context.Context) (target.Machine, error) {
	imageStore, err := compose.connectImageStore()
	if err != nil {
		return target.Machine{}, err
	}
	platform, err := imageStore.GetPlatform(ctx)
	if err != nil {
		return target.Machine{}, err
	}
	return target.Machine{Platform: platform}, nil
}

// FindImages returns the images that the Docker has among imageNames, each with the
// name by which the Docker runs it.
func (compose *Orchestrator) FindImages(ctx context.Context, imageNames []string) (map[string]string, error) {
	imageStore, err := compose.connectImageStore()
	if err != nil {
		return nil, err
	}
	return imageStore.FindImages(ctx, imageNames)
}

// LoadImage loads an image into the Docker.
func (compose *Orchestrator) LoadImage(ctx context.Context, image target.Image, reportSentBytes func(sentBytes int64)) error {
	imageStore, err := compose.connectImageStore()
	if err != nil {
		return err
	}
	return imageStore.LoadImage(ctx, image, reportSentBytes)
}

// RemoveImage removes an image from the Docker.
func (compose *Orchestrator) RemoveImage(ctx context.Context, imageName string) error {
	imageStore, err := compose.connectImageStore()
	if err != nil {
		return err
	}
	return imageStore.RemoveImage(ctx, imageName)
}
