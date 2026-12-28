package images

import (
	"context"
	"maps"
	"slices"
	"sync"

	"golang.org/x/sync/errgroup"
)

// maxParallelReads is how many manifests are read from the registries at once.
const maxParallelReads = 8

// FindMissingImages returns the images that the target does not have, each with the
// reason why nemo cannot load it, or nil if it can. imageSourcesByName is what
// ListImageSources returns for each image. Only the manifests of the images are read.
func (l Loader) FindMissingImages(ctx context.Context, imageSourcesByName map[string][]string) (map[string]error, error) {
	runNamesByImageName, err := l.TargetImageLoader.FindImages(ctx, slices.Collect(maps.Keys(imageSourcesByName)))
	if err != nil {
		return nil, err
	}
	machine, err := l.TargetImageLoader.GetMachine(ctx)
	if err != nil {
		return nil, err
	}

	loadErrorsByMissingImage := map[string]error{}
	var mutex sync.Mutex
	group, ctx := errgroup.WithContext(ctx)
	group.SetLimit(maxParallelReads)
	for targetImageName, imageSources := range imageSourcesByName {
		if runNamesByImageName[targetImageName] != "" {
			continue
		}
		group.Go(func() error {
			_, loadError := l.openFirstAvailable(ctx, imageSources, machine)
			mutex.Lock()
			defer mutex.Unlock()
			loadErrorsByMissingImage[targetImageName] = loadError
			return ctx.Err()
		})
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}
	return loadErrorsByMissingImage, nil
}
