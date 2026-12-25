package oci

import (
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	cnab "github.com/cnabio/cnab-go/bundle"
	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/registry"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/layout"
	"github.com/google/go-containerregistry/pkg/v1/random"
)

// testBench has a registry in memory, a folder of OCI layouts, and in it the
// images of a bundle: gill, and server, which is for two platforms.
type testBench struct {
	*Source
	t *testing.T
	// registryAddress is docker://HOST:PORT.
	registryAddress string
	folder          string

	mu sync.Mutex
	// requests are those that the registry had: GET /v2/….
	requests []string
	// interceptRequest answers instead of the registry, unless it returns false.
	interceptRequest func(http.ResponseWriter, *http.Request) bool
}

func newTestBench(t *testing.T) *testBench {
	t.Helper()
	bench := &testBench{
		Source: &Source{keychain: authn.NewMultiKeychain()},
		t:      t,
		folder: t.TempDir(),
	}

	registryHandler := registry.New(registry.Logger(log.New(io.Discard, "", 0)))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bench.mu.Lock()
		bench.requests = append(bench.requests, r.Method+" "+r.URL.Path)
		interceptRequest := bench.interceptRequest
		bench.mu.Unlock()
		if interceptRequest != nil && interceptRequest(w, r) {
			return
		}
		registryHandler.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	bench.registryAddress = "docker://" + strings.TrimPrefix(server.URL, "http://")

	bench.writeRandomImage("gill")
	serverImage, err := random.Index(64, 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	bench.writeLayout("server", serverImage)
	return bench
}

func (b *testBench) registryHost() string {
	return strings.TrimPrefix(b.registryAddress, "docker://")
}

func (b *testBench) interceptRequests(interceptRequest func(http.ResponseWriter, *http.Request) bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.interceptRequest = interceptRequest
}

func (b *testBench) layoutPath(name string) string {
	return filepath.Join(b.folder, name+".oci")
}

func (b *testBench) layoutAddress(name string) string {
	return "oci:" + b.layoutPath(name)
}

func (b *testBench) blobPath(layoutName, digest string) string {
	algorithm, hex, _ := strings.Cut(digest, ":")
	return filepath.Join(b.layoutPath(layoutName), "blobs", algorithm, hex)
}

func (b *testBench) writeRandomImage(name string) {
	b.t.Helper()
	image, err := random.Image(64, 2)
	if err != nil {
		b.t.Fatal(err)
	}
	b.writeLayout(name, image)
}

// writeLayout writes a layout that has one image, a v1.Image or a v1.ImageIndex,
// as docker buildx build --output type=oci does.
func (b *testBench) writeLayout(name string, content any) {
	b.t.Helper()
	path, err := layout.Write(b.layoutPath(name), empty.Index)
	if err != nil {
		b.t.Fatal(err)
	}
	switch content := content.(type) {
	case v1.Image:
		err = path.AppendImage(content)
	case v1.ImageIndex:
		err = path.AppendIndex(content)
	default:
		b.t.Fatalf("%T is not an image", content)
	}
	if err != nil {
		b.t.Fatal(err)
	}
}

// buildBundle returns the bundle.json of a bundle of gill and server, and where
// these images are.
func (b *testBench) buildBundle(version string) (bundleJSON []byte, images map[string]string) {
	b.t.Helper()
	images = map[string]string{}
	baseImages := map[string]cnab.BaseImage{}
	for _, name := range []string{"gill", "server"} {
		image, err := b.ResolveImage(b.t.Context(), b.layoutAddress(name))
		if err != nil {
			b.t.Fatal(err)
		}
		images[name+":dev"] = image.Address
		baseImages[name] = cnab.BaseImage{
			ImageType: "docker",
			Image:     name + ":dev",
			Digest:    image.Digest,
			Size:      uint64(image.Size),
			MediaType: image.MediaType,
		}
	}
	document := cnab.Bundle{
		SchemaVersion:    "1.2.0",
		Name:             "api",
		Version:          version,
		Description:      "<the> API & its server",
		InvocationImages: []cnab.InvocationImage{{BaseImage: baseImages["gill"]}},
		Images:           map[string]cnab.Image{"server": {BaseImage: baseImages["server"]}},
	}
	bundleJSON, err := document.Marshal()
	if err != nil {
		b.t.Fatal(err)
	}
	return bundleJSON, images
}

// pushBundle builds a bundle, and pushes it to an address.
func (b *testBench) pushBundle(version, address string) (pushedAddress, digest string, bundleJSON []byte) {
	b.t.Helper()
	bundleJSON, images := b.buildBundle(version)
	pushedAddress, err := b.Push(b.t.Context(), bundleJSON, images, address)
	if err != nil {
		b.t.Fatal(err)
	}
	_, digest, _ = strings.Cut(pushedAddress, "@")
	return pushedAddress, digest, bundleJSON
}

// destinations returns an address in each kind of place that a bundle is
// written to.
func (b *testBench) destinations() map[string]string {
	return map[string]string{
		"a registry": b.registryAddress + "/shop/api",
		"a layout":   "oci:" + filepath.Join(b.folder, "out", "api.oci"),
	}
}
