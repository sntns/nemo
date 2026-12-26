package dockerimage

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/docker"
	"github.com/sntns/nemo/next/pkg/errdefs"
)

const (
	// swarmTaskLabel is the label that Swarm puts on the container of a task.
	swarmTaskLabel = "com.docker.swarm.task.id"
	// containerReleaseTimeout is the time that nemo gives Swarm to remove the
	// containers of the tasks that ended.
	containerReleaseTimeout = 15 * time.Second
	containerPollInterval   = 250 * time.Millisecond
)

// RemoveImage removes an image by its name, and by the tag that nemo gave it.
// It does nothing if the image does not exist, and returns errdefs.ErrConflict
// if the image is in use.
func (store *Store) RemoveImage(ctx context.Context, imageName string) error {
	if err := store.removeImageReference(ctx, imageName, imageName); err != nil {
		return err
	}
	tagPrefix, err := buildLoadedTagPrefix(imageName)
	if err != nil {
		return nil // nemo loads no image without a digest
	}
	_, loadedTags, err := store.listImageNames(ctx)
	if err != nil {
		return err
	}
	for tag := range loadedTags {
		if !strings.HasPrefix(tag, tagPrefix) {
			continue
		}
		if err := store.removeImageReference(ctx, imageName, tag); err != nil {
			return err
		}
	}
	return nil
}

// removeImageReference removes one of the names of an image. If only containers
// of ended Swarm tasks use the image, it tries again, because Swarm removes
// them a moment later.
func (store *Store) removeImageReference(ctx context.Context, imageName, imageReference string) error {
	deadline := time.Now().Add(containerReleaseTimeout)
	for {
		_, err := store.dockerClient.API().ImageRemove(ctx, imageReference, client.ImageRemoveOptions{PruneChildren: true})
		if err == nil || docker.IsNotFound(err) {
			return nil
		}
		if !docker.IsInUse(err) {
			return fmt.Errorf("removing image %s: %w", imageName, err)
		}
		inUseError := errdefs.Errorf(errdefs.ErrConflict, "image %s is in use: %w", imageName, err)
		if time.Now().After(deadline) {
			return inUseError
		}
		containers, err := store.dockerClient.ContainerList(ctx, client.Filters{}.Add("ancestor", imageReference))
		if err != nil {
			return inUseError
		}
		for _, summary := range containers {
			if summary.Labels[swarmTaskLabel] == "" || summary.State == container.StateRunning {
				return inUseError
			}
		}
		select {
		case <-ctx.Done():
			return inUseError
		case <-time.After(containerPollInterval):
		}
	}
}
