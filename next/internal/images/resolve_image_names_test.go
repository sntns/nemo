package images_test

import (
	"context"
	"errors"
	"maps"
	"testing"

	"github.com/sntns/nemo/next/internal/images"
	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/target"
)

const imagesBundleJSON = `{
	"schemaVersion": "1.2.0",
	"name": "api",
	"version": "1.4.0",
	"invocationImages": [{"imageType": "docker", "image": "shop/installer:1"}],
	"images": {"api": {"imageType": "docker", "image": "shop/api:1"}}
}`

// fakeImageLoader is a target that has these images: the names that it runs them by, by
// their names.
type fakeImageLoader map[string]string

func (f fakeImageLoader) GetMachine(context.Context) (target.Machine, error) {
	return target.Machine{}, nil
}

func (f fakeImageLoader) FindImages(_ context.Context, imageNames []string) (map[string]string, error) {
	runNamesByImageName := map[string]string{}
	for _, imageName := range imageNames {
		if f[imageName] != "" {
			runNamesByImageName[imageName] = f[imageName]
		}
	}
	return runNamesByImageName, nil
}

func (f fakeImageLoader) LoadImage(context.Context, target.Image, func(sentBytes int64)) error {
	return nil
}

func TestResolveImageNames(t *testing.T) {
	registryImages := map[string]string{
		"shop/installer:1": "registry.example.com/shop@sha256:11",
		"shop/api:1":       "registry.example.com/shop@sha256:22",
	}
	formerImages := map[string]string{
		"shop/installer:1": "former.example.com/shop@sha256:11",
		"shop/api:1":       "former.example.com/shop@sha256:22",
	}
	loadedImages := map[string]string{
		"shop/installer:1": "shop/installer@sha256:11",
		"shop/api:1":       "shop/api@sha256:22",
	}
	loadedImageSources := map[string]string{
		"shop/installer@sha256:11": "registry.example.com/shop@sha256:11",
		"shop/api@sha256:22":       "registry.example.com/shop@sha256:22",
	}
	tests := []struct {
		name           string
		images         map[string]string
		imageSources   map[string]string
		deployedImages map[string]string
		// targetImages are the images of the target. If it is nil, nemo cannot load images
		// on the target.
		targetImages               fakeImageLoader
		installersRunOutsideTarget bool

		expectedRelocationMap        map[string]string
		expectedLoadedInstallerImage string
		expectedErrorKind            error
	}{
		{
			name:                  "the target pulls the images",
			images:                registryImages,
			targetImages:          fakeImageLoader{},
			expectedRelocationMap: registryImages,
		},
		{
			name:   "the bundle was copied, and the target has the images under their former names",
			images: registryImages,
			targetImages: fakeImageLoader{
				"former.example.com/shop@sha256:11": "former.example.com/shop@sha256:11",
				"former.example.com/shop@sha256:22": "former.example.com/shop@sha256:22",
			},
			deployedImages:               formerImages,
			expectedRelocationMap:        formerImages,
			expectedLoadedInstallerImage: "former.example.com/shop@sha256:11",
		},
		{
			name:                  "the bundle was copied, and the target cannot say what it has",
			images:                registryImages,
			deployedImages:        formerImages,
			expectedRelocationMap: registryImages,
		},
		{
			name:         "nemo loaded the images",
			images:       loadedImages,
			imageSources: loadedImageSources,
			targetImages: fakeImageLoader{
				"shop/installer@sha256:11": "sha256:4e",
				"shop/api@sha256:22":       "shop/api@sha256:22",
			},
			expectedRelocationMap: map[string]string{
				"shop/installer:1": "sha256:4e",
				"shop/api:1":       "shop/api@sha256:22",
			},
			expectedLoadedInstallerImage: "sha256:4e",
		},
		{
			name:              "nemo loads the images, and the target does not have the installer",
			images:            loadedImages,
			imageSources:      loadedImageSources,
			targetImages:      fakeImageLoader{},
			expectedErrorKind: errdefs.ErrNotFound,
		},
		{
			name:              "nemo loaded the images, and cannot load any on this target",
			images:            loadedImages,
			imageSources:      loadedImageSources,
			expectedErrorKind: errdefs.ErrUnsupported,
		},
		{
			name:         "the installer runs outside the target",
			images:       loadedImages,
			imageSources: loadedImageSources,
			targetImages: fakeImageLoader{
				"shop/api@sha256:22": "shop/api@sha256:22",
			},
			installersRunOutsideTarget: true,
			expectedRelocationMap: map[string]string{
				"shop/installer:1": "registry.example.com/shop@sha256:11",
				"shop/api:1":       "shop/api@sha256:22",
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			bundle, err := load.DecodeBundle("docker://registry.example.com/shop:1", "registry.example.com/shop", "sha256:1", []byte(imagesBundleJSON))
			if err != nil {
				t.Fatal(err)
			}
			bundle.Images = tc.images
			bundle.ImageSources = tc.imageSources
			bundle.DeployedImages = tc.deployedImages
			loader := images.Loader{InstallersRunOutsideTarget: tc.installersRunOutsideTarget}
			if tc.targetImages != nil {
				loader.TargetImageLoader = tc.targetImages
			}

			relocationMap, loadedInstallerImage, err := loader.ResolveImageNames(t.Context(), bundle)

			if !errors.Is(err, tc.expectedErrorKind) {
				t.Fatalf("expected the error kind %v, got %v", tc.expectedErrorKind, err)
			}
			if !maps.Equal(relocationMap, tc.expectedRelocationMap) {
				t.Errorf("expected the relocation map %v, got %v", tc.expectedRelocationMap, relocationMap)
			}
			if loadedInstallerImage != tc.expectedLoadedInstallerImage {
				t.Errorf("expected the installer %q, got %q", tc.expectedLoadedInstallerImage, loadedInstallerImage)
			}
		})
	}
}
