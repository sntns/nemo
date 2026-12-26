package load_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/manifest"
)

// The CNAB specification (101, Required Extensions) wants a runtime to say which
// required extension it does not support, before it runs the bundle.
func TestLoadBundleWithUnsupportedRequiredExtension(t *testing.T) {
	bundleJSON := strings.Replace(proxyBundleJSON, "{", `{
		"requiredExtensions": ["com.example.gpu"],
		"custom": {"com.example.gpu": {}},`, 1)
	installation := manifest.Installation{
		Name:   "proxy",
		Bundle: manifest.BundleRef{Version: "1.4.0"},
	}
	loader := newLoader(singleBundleSource{bundleJSON: bundleJSON}, installation)

	_, err := loader.LoadBundle(t.Context(), installation)
	if !errors.Is(err, errdefs.ErrUnsupported) {
		t.Fatalf("expected an unsupported bundle, got %v", err)
	}
	if !strings.Contains(err.Error(), "unsupported required extension: com.example.gpu") {
		t.Errorf("expected the name of the extension, got %v", err)
	}
}
