package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"maps"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/sntns/nemo/pkg/bundle"
	"github.com/sntns/nemo/pkg/driver"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/event"
	"github.com/sntns/nemo/pkg/records/memory"
	"github.com/sntns/nemo/pkg/target"
)

const manifestWithLoadedImages = `
schemaVersion: 1
name: shop
target:
  orchestrator: swarm
  images: load
remote: oci:FOLDER/{{.Component}}.oci
installations:
  - name: database
    bundle:
      version: 16.2.0
  - name: api
    bundle:
      version: 1.4.0
`

// fakeLayouts has the bundles of the shop in OCI layouts, one per installation, with
// their images.
type fakeLayouts struct {
	mutex  sync.Mutex
	folder string
	// bundles are found by their address, and by their address and their digest.
	bundles map[string]bundle.PulledBundle
	// existingImages are the addresses of the images that can be opened.
	existingImages map[string]bool
	// onOpenBlob is called when a blob of an image is read, or is nil.
	onOpenBlob func()
	// damagedImages are the addresses of the images whose content cannot be read.
	damagedImages map[string]bool
}

var (
	_ bundle.Source      = (*fakeLayouts)(nil)
	_ bundle.ImageSource = (*fakeLayouts)(nil)
)

// newWorldWithLayouts returns a world whose bundles are in layouts, and the stack that
// has their images loaded on its target.
func newWorldWithLayouts(t *testing.T) (*fakeWorld, *fakeLayouts, Stack) {
	t.Helper()
	layouts := &fakeLayouts{
		folder:         t.TempDir(),
		bundles:        map[string]bundle.PulledBundle{},
		existingImages: map[string]bool{},
		damagedImages:  map[string]bool{},
	}
	layouts.buildBundle(t, "database", "16.2.0", "1")
	layouts.buildBundle(t, "api", "1.4.0", "1")

	world := newFakeWorld(t)
	world.engine.bundleSource = layouts
	world.driver.RegisterProgram("gill", func(_ context.Context, operation driver.Operation, _ event.Sink) driver.Exit {
		if operation.Action == "io.cnab.status" {
			return driver.Exit{Outputs: map[string][]byte{"status": []byte(`{"status":"Ready"}`)}}
		}
		return driver.Exit{Outputs: map[string][]byte{"url": []byte("postgres://shop_database:5432")}}
	})
	return world, layouts, layouts.newStack(t, manifestWithLoadedImages)
}

// newStack returns the stack of a manifest whose bundles are in the layouts.
func (l *fakeLayouts) newStack(t *testing.T, manifestYAML string) Stack {
	t.Helper()
	return Stack{
		Manifest: decodeManifest(t, strings.ReplaceAll(manifestYAML, "FOLDER", l.folder)),
		Records:  memory.New(nil),
	}
}

func (l *fakeLayouts) bundleAddress(installationName string) string {
	return "oci:" + filepath.Join(l.folder, installationName+".oci")
}

// buildBundle writes the bundle of an installation in its layout, in place of the one
// that is there. Its images are gill, the installer that all the bundles share, and the
// image of its service, which changes with the build number.
func (l *fakeLayouts) buildBundle(t *testing.T, installationName, version, buildNumber string) {
	t.Helper()
	bundleAddress := l.bundleAddress(installationName)
	serviceImage := "shop/" + installationName
	installerDigest := computeImageDigest("gill", "1")
	serviceDigest := computeImageDigest(serviceImage, buildNumber)

	registry := newShopRegistry(t)
	registryBundle := registry.bundles["docker://registry.example.com/shop/"+installationName+":"+version]
	document := decodeBundleDocument(t, string(registryBundle.JSON))
	document["description"] = "build " + buildNumber
	document["invocationImages"] = []any{
		map[string]any{
			"imageType":     "docker",
			"image":         "gill:dev",
			"contentDigest": installerDigest,
		},
	}
	document["images"] = map[string]any{
		installationName: map[string]any{
			"imageType":     "docker",
			"image":         serviceImage + ":dev",
			"contentDigest": serviceDigest,
		},
	}
	document["actions"] = map[string]any{
		"io.cnab.status": map[string]any{},
		"backup":         map[string]any{},
	}
	outputs, ok := document["outputs"].(map[string]any)
	if !ok {
		outputs = map[string]any{}
	}
	outputs["status"] = map[string]any{
		"definition": "text",
		"path":       "/cnab/app/outputs/status",
		"applyTo":    []any{"io.cnab.status"},
	}
	document["outputs"] = outputs
	bundleJSON, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}

	l.existingImages[bundleAddress+"@"+installerDigest] = true
	l.existingImages[bundleAddress+"@"+serviceDigest] = true
	l.addBundle(bundle.PulledBundle{
		Address: bundleAddress,
		Digest:  computeDigest(bundleJSON),
		JSON:    bundleJSON,
		Images: map[string]string{
			"gill:dev":            bundleAddress + "@" + installerDigest,
			serviceImage + ":dev": bundleAddress + "@" + serviceDigest,
		},
	})
}

func (l *fakeLayouts) addBundle(builtBundle bundle.PulledBundle) {
	l.bundles[builtBundle.Address] = builtBundle
	l.bundles[builtBundle.Address+"@"+builtBundle.Digest] = builtBundle
}

// removeAll removes the layouts from the disk.
func (l *fakeLayouts) removeAll() {
	clear(l.bundles)
	clear(l.existingImages)
}

// copyImagesToRegistry puts the images of the bundles in a registry. The bundles say
// that they are there.
func (l *fakeLayouts) copyImagesToRegistry() {
	for bundleKey, copiedBundle := range l.bundles {
		copiedBundle.Images = maps.Clone(copiedBundle.Images)
		for imageName, imageAddress := range copiedBundle.Images {
			_, digest, _ := strings.Cut(imageAddress, "@")
			copiedBundle.Images[imageName] = "mirror.example.com/shop@" + digest
			l.existingImages["mirror.example.com/shop@"+digest] = true
		}
		l.bundles[bundleKey] = copiedBundle
	}
}

// removeNemoExtensions makes the bundles those of another tool: nemo does not know what
// their installers do with the target.
func (l *fakeLayouts) removeNemoExtensions(t *testing.T) {
	t.Helper()
	for _, changedBundle := range maps.Clone(l.bundles) {
		document := decodeBundleDocument(t, string(changedBundle.JSON))
		custom := document["custom"].(map[string]any)
		maps.DeleteFunc(custom, func(extensionName string, _ any) bool {
			return strings.HasPrefix(extensionName, "io.nemo")
		})
		bundleJSON, err := json.Marshal(document)
		if err != nil {
			t.Fatal(err)
		}
		changedBundle.JSON = bundleJSON
		changedBundle.Digest = computeDigest(bundleJSON)
		l.addBundle(changedBundle)
	}
}

// Pull implements bundle.Source.
func (l *fakeLayouts) Pull(_ context.Context, address, digest string) (bundle.PulledBundle, error) {
	l.mutex.Lock()
	defer l.mutex.Unlock()
	bundleKey := address
	if digest != "" {
		bundleKey = address + "@" + digest
	}
	foundBundle, exists := l.bundles[bundleKey]
	if !exists {
		return bundle.PulledBundle{}, errdefs.Errorf(errdefs.ErrNotFound, "%s: the OCI layout is empty", address)
	}
	return foundBundle, nil
}

// OpenImage implements bundle.ImageSource.
func (l *fakeLayouts) OpenImage(_ context.Context, address, platform string) (target.Image, error) {
	l.mutex.Lock()
	defer l.mutex.Unlock()
	if !l.existingImages[address] {
		return target.Image{}, errdefs.Errorf(errdefs.ErrNotFound, "%s: it is not there", address)
	}
	if platform != "linux/arm64" {
		return target.Image{}, errdefs.Errorf(errdefs.ErrNotFound, "%s: the image is available for linux/arm64, but not for %s", address, platform)
	}
	_, digest, _ := strings.Cut(address, "@")
	return target.Image{
		Name:      address,
		Manifests: []target.Blob{l.newBlob(address, "manifest of "+digest)},
		Config:    l.newBlob(address, "config of "+digest),
		Layers:    []target.Blob{l.newBlob(address, "layer")},
	}, nil
}

func (l *fakeLayouts) newBlob(imageAddress, content string) target.Blob {
	return target.Blob{
		Digest: computeDigest([]byte(content)),
		Size:   int64(len(content)),
		Open: func() (io.ReadCloser, error) {
			if l.onOpenBlob != nil {
				l.onOpenBlob()
			}
			if l.damagedImages[imageAddress] {
				return nil, errdefs.Errorf(errdefs.ErrIntegrity, "it is damaged")
			}
			return io.NopCloser(bytes.NewReader([]byte(content))), nil
		},
	}
}

func computeImageDigest(imageName, buildNumber string) string {
	return computeDigest([]byte(imageName + buildNumber))
}

// computeImageConfigDigest returns what a Docker without the containerd image store
// calls an image once it is loaded.
func computeImageConfigDigest(imageName, buildNumber string) string {
	return computeDigest([]byte("config of " + computeImageDigest(imageName, buildNumber)))
}

// formatLoadedImage returns the name that nemo gives to an image that it loads.
func formatLoadedImage(imageName, buildNumber string) string {
	return imageName + "@" + computeImageDigest(imageName, buildNumber)
}
