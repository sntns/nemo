package images

import "context"

// LoadImage loads an image on the target. It returns true, and loads nothing, if the
// target has the image already. imageSources is what ListImageSources returns for the
// image. onProgress receives how many bytes were sent, and how many there are.
func (l Loader) LoadImage(ctx context.Context, targetImageName string, imageSources []string, onProgress func(sentBytes, totalBytes int64)) (unchanged bool, err error) {
	runNamesByImageName, err := l.TargetImageLoader.FindImages(ctx, []string{targetImageName})
	if err != nil {
		return false, err
	}
	if runNamesByImageName[targetImageName] != "" {
		return true, nil
	}

	machine, err := l.TargetImageLoader.GetMachine(ctx)
	if err != nil {
		return false, err
	}
	image, err := l.openFirstAvailable(ctx, imageSources, machine)
	if err != nil {
		return false, err
	}
	image.Name = targetImageName

	var totalBytes int64
	for _, blob := range image.Blobs() {
		totalBytes += blob.Size
	}
	err = l.TargetImageLoader.LoadImage(ctx, image, func(sentBytes int64) {
		onProgress(min(sentBytes, totalBytes), totalBytes)
	})
	return false, err
}
