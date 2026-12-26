package images

import (
	"context"

	"github.com/sntns/nemo/next/pkg/bundle"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/target"
)

// openFirstAvailable opens an image from the first of its sources that has it. If none has
// it, the error is that of the first source.
func (l Loader) openFirstAvailable(ctx context.Context, imageSources []string, machine target.Machine) (target.Image, error) {
	imageReader, ok := l.BundleSource.(bundle.ImageSource)
	if !ok {
		return target.Image{}, errdefs.Errorf(errdefs.ErrUnsupported, "this version of nemo cannot read images")
	}
	var firstError error
	for _, imageSource := range imageSources {
		image, err := imageReader.OpenImage(ctx, imageSource, machine.Platform)
		if err != nil {
			if firstError == nil {
				firstError = err
			}
			continue
		}
		return image, nil
	}
	return target.Image{}, firstError
}
