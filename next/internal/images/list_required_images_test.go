package images_test

import (
	"slices"
	"testing"

	"github.com/sntns/nemo/next/internal/images"
	"github.com/sntns/nemo/next/internal/load"
)

// An installer that ran on the target once, and whose driver is now outside the target,
// has an image that nemo could load: the target has no use for it.
func TestListRequiredImagesInstallerOutsideTarget(t *testing.T) {
	bundle, err := load.DecodeBundle("oci:/bundles/api", "", "sha256:1", []byte(`{
		"schemaVersion": "1.2.0",
		"name": "api",
		"version": "1.0.0",
		"invocationImages": [{"imageType": "docker", "image": "shop/api-installer:1.0.0"}]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	bundle.ImageSources = map[string]string{"shop/api-installer:1.0.0": "oci:/bundles/api"}

	tests := []struct {
		name                       string
		installersRunOutsideTarget bool
		expectedImages             []string
	}{
		{
			name:           "installers on the target",
			expectedImages: []string{"shop/api-installer:1.0.0"},
		},
		{
			name:                       "installers outside the target",
			installersRunOutsideTarget: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			loader := images.Loader{InstallersRunOutsideTarget: tc.installersRunOutsideTarget}
			requiredImages := loader.ListRequiredImages(bundle, "uninstall")
			if !slices.Equal(requiredImages, tc.expectedImages) {
				t.Errorf("expected %v, got %v", tc.expectedImages, requiredImages)
			}
		})
	}
}
