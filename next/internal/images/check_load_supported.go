package images

import "github.com/sntns/nemo/next/pkg/errdefs"

// CheckLoadSupported returns why nemo cannot load an image on the target, or nil if
// it can.
func (l Loader) CheckLoadSupported(orchestratorName string) errdefs.Diagnostics {
	if l.TargetImageLoader != nil {
		return nil
	}
	if orchestratorName == "" {
		return errdefs.NewInvalidFieldError("target.orchestrator", "required to load images on the target (target.images: load)")
	}
	problem := errdefs.NewErrorDiagnostic("target.images", errdefs.ErrUnsupported, "loading images is not supported on a %s target", orchestratorName)
	return errdefs.Diagnostics{
		problem.WithDetail("Copy the bundles to a registry that the target can pull from, with nemo bundle copy."),
	}
}
