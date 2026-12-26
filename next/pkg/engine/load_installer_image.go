package engine

import (
	"context"
	"fmt"

	"github.com/sntns/nemo/next/internal/images"
	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/plan"
)

// loadInstallerImage loads the image that an action runs from, if nemo loads those of
// the bundle and the target does not have it.
func (s *stackSession) loadInstallerImage(ctx context.Context, connection targetConnection, installationName string, bundle load.RenderedBundle, action string) error {
	imageLoader := s.newImageLoader(connection)
	problems := imageLoader.CheckImagesReachable(installationName, bundle.Bundle)
	if len(problems) > 0 {
		return problems
	}
	requiredImages := imageLoader.ListRequiredImages(bundle.Bundle, action)
	hasInstallerImage, err := imageLoader.HasInstallerImage(ctx, bundle.Bundle)
	if err != nil {
		return err
	}
	if hasInstallerImage || len(requiredImages) == 0 {
		return nil
	}
	problems = imageLoader.CheckLoadSupported(s.manifest.Target.Orchestrator)
	if len(problems) > 0 {
		return problems
	}

	for _, targetImageName := range requiredImages {
		imageSources := images.ListImageSources(targetImageName, map[string]load.RenderedBundle{installationName: bundle})
		loadStep := event.Event{
			Action:   event.Action(plan.ActionLoad),
			Resource: "image:" + targetImageName,
		}
		err := event.RunStep(s.events, loadStep, func() error {
			ignoreProgress := func(sentBytes, totalBytes int64) {}
			_, err := imageLoader.LoadImage(ctx, targetImageName, imageSources, ignoreProgress)
			return err
		})
		if err != nil {
			return fmt.Errorf("%s: the installer image is not on the target and cannot be loaded: %w", installationName, err)
		}
	}
	return nil
}
