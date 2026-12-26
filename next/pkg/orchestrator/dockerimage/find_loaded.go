package dockerimage

import (
	"context"
	"strings"
)

// FindLoadedImages returns the images that this Docker has among imageNames,
// which are all written name@digest. The value for an image is the name that
// this Docker has for it: name@digest in the containerd store, an image ID in
// the older one.
func (store *Store) FindLoadedImages(ctx context.Context, imageNames []string) (map[string]string, error) {
	digestNames, loadedTags, err := store.listImageNames(ctx)
	if err != nil {
		return nil, err
	}
	loadedImages := map[string]string{}
	for _, imageName := range imageNames {
		tagPrefix, err := buildLoadedTagPrefix(imageName)
		if err != nil {
			return nil, err
		}
		if digestNames[normalizeImageName(imageName)] {
			loadedImages[imageName] = imageName
			continue
		}
		for tag, imageID := range loadedTags {
			taggedID, ok := strings.CutPrefix(tag, tagPrefix)
			// The tag ends with the ID of the image that it was given to.
			// Ignore a tag that somebody has moved to another image.
			if ok && imageID == "sha256:"+taggedID {
				loadedImages[imageName] = imageID
			}
		}
	}
	return loadedImages, nil
}
