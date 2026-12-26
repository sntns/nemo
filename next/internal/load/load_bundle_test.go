package load_test

import (
	"context"
	"errors"
	"testing"

	"github.com/sntns/nemo/next/pkg/bundle"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/target"
)

// untaggedImageSource gives the address of an image without its digest.
type untaggedImageSource struct {
	singleBundleSource
}

func (s untaggedImageSource) Pull(ctx context.Context, address, digest string) (bundle.PulledBundle, error) {
	pulledBundle, err := s.singleBundleSource.Pull(ctx, address, digest)
	if err != nil {
		return bundle.PulledBundle{}, err
	}
	pulledBundle.Images = map[string]string{"gill:1": "registry.example.com/gill:1"}
	return pulledBundle, nil
}

func TestLoadBundleRefusesAnImageWithoutDigest(t *testing.T) {
	installation := manifest.Installation{
		Name:   "proxy",
		Bundle: manifest.BundleRef{Version: "1.4.0"},
	}
	loader := newLoader(untaggedImageSource{singleBundleSource{bundleJSON: proxyBundleJSON}}, installation)
	loader.Manifest.Target.Images = target.ImagesLoad

	_, err := loader.LoadBundle(t.Context(), installation)
	if !errors.Is(err, errdefs.ErrInvalid) {
		t.Errorf("expected a refusal, got %v", err)
	}
}
