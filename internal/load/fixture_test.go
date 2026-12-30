package load_test

import (
	"context"
	"strings"
	"sync"

	"github.com/sntns/nemo/internal/load"
	"github.com/sntns/nemo/pkg/bundle"
	"github.com/sntns/nemo/pkg/event"
	"github.com/sntns/nemo/pkg/manifest"
)

const (
	apiRepository = "registry.example.com/shop/api"
	apiAddress    = "docker://" + apiRepository + ":1.4.0"
	apiImage      = apiRepository + ":1.4.0-installer"
	apiBundleJSON = `{
		"schemaVersion": "1.2.0", "name": "api", "version": "1.4.0",
		"invocationImages": [{"imageType": "docker", "image": "` + apiImage + `"}]
	}`
)

// fakeRegistry has the bundle of api at every address, and records what it is asked.
type fakeRegistry struct {
	mutex  sync.Mutex
	digest string
	images map[string]string
	err    error
	pulls  []string
}

func (r *fakeRegistry) Pull(_ context.Context, address, digest string) (bundle.PulledBundle, error) {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	r.pulls = append(r.pulls, strings.TrimSpace(address+" "+digest))
	return bundle.PulledBundle{
		Address: address,
		Digest:  r.digest,
		JSON:    []byte(apiBundleJSON),
		Images:  r.images,
	}, r.err
}

// emptyRenderer finds nothing in any bundle.
type emptyRenderer struct{}

func (emptyRenderer) Render(load.RenderRequest) (load.BundleResources, error) {
	return load.BundleResources{}, nil
}

func newLoader(source bundle.Source, installations ...manifest.Installation) load.BundleLoader {
	return load.BundleLoader{
		Manifest: &manifest.Manifest{
			Name:          "shop",
			Remote:        "docker://registry.example.com/shop/{{.Component}}:{{.Version}}",
			Installations: installations,
		},
		Source:   source,
		Renderer: emptyRenderer{},
		Events:   event.Discard,
	}
}
