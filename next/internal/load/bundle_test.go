package load_test

import (
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/internal/load"
)

// The installer runs by its digest: its tag may have moved.
func TestInstallerImage(t *testing.T) {
	bundleJSON := fmt.Sprintf(`{
		"schemaVersion": "1.2.0", "name": "api", "version": "1.4.0",
		"invocationImages": [{"imageType": "docker", "image": "%s", "contentDigest": "sha256:bb"}]
	}`, apiImage)
	bundle, err := load.DecodeBundle(apiAddress, apiRepository, "sha256:aa", []byte(bundleJSON))
	if err != nil {
		t.Fatal(err)
	}
	expectedImage := apiImage + "@sha256:bb"
	if bundle.InstallerImage() != expectedImage {
		t.Errorf("expected the image %s, got %s", expectedImage, bundle.InstallerImage())
	}
}

func TestListOutputPaths(t *testing.T) {
	bundleJSON := fmt.Sprintf(`{
		"schemaVersion": "1.2.0", "name": "api", "version": "1.4.0",
		"invocationImages": [{"imageType": "docker", "image": "%s"}],
		"definitions": {"text": {"type": "string"}},
		"outputs": {
			"url": {"definition": "text", "path": "/cnab/app/outputs/url"},
			"report": {"definition": "text", "path": "/cnab/app/outputs/report", "applyTo": ["uninstall"]}
		}
	}`, apiImage)
	bundle, err := load.DecodeBundle(apiAddress, apiRepository, "sha256:aa", []byte(bundleJSON))
	if err != nil {
		t.Fatal(err)
	}
	expectedPaths := map[string]string{"url": "/cnab/app/outputs/url"}
	if outputPaths := bundle.ListOutputPaths("install"); !maps.Equal(outputPaths, expectedPaths) {
		t.Errorf("expected the outputs %v, got %v", expectedPaths, outputPaths)
	}
}

// ResolveInputs takes the defaults of a bundle as they are: they are checked when the
// bundle is decoded.
func TestDecodeBundleWithInvalidDefault(t *testing.T) {
	bundleJSON := fmt.Sprintf(`{
		"schemaVersion": "1.2.0", "name": "api", "version": "1.4.0",
		"invocationImages": [{"imageType": "docker", "image": "%s"}],
		"definitions": {"replicas": {"type": "integer", "default": 9, "maximum": 5}},
		"parameters": {"replicas": {"definition": "replicas", "destination": {"env": "REPLICAS"}}}
	}`, apiImage)
	_, err := load.DecodeBundle(apiAddress, apiRepository, "sha256:aa", []byte(bundleJSON))
	if err == nil || !strings.Contains(err.Error(), "maximum: got 9, want 5") {
		t.Errorf("expected the default to be refused, got %v", err)
	}
}
