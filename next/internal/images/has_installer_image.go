package images

import (
	"context"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/errdefs"
)

// HasInstallerImage returns true if nemo loads the image of the installer of a bundle, and
// the target has this image already, under its name or under that of the last run.
func (l Loader) HasInstallerImage(ctx context.Context, bundle load.Bundle) (bool, error) {
	if l.TargetImageLoader == nil || l.InstallersRunOutsideTarget {
		return false, nil
	}
	if bundle.ImageSources == nil || isInstallerPulled(bundle) {
		return false, nil
	}
	_, loadedInstallerImage, err := l.ResolveImageNames(ctx, bundle)
	if errdefs.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return loadedInstallerImage != "", nil
}
