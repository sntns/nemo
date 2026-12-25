package oci

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"

	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/layout"
	"github.com/google/go-containerregistry/pkg/v1/validate"

	"github.com/sntns/nemo/next/pkg/errdefs"
)

// The records and a plan know a bundle by its digest.
func TestCopyKeepsTheDigest(t *testing.T) {
	bench := newTestBench(t)
	_, digest, bundleJSON := bench.pushBundle("1.4.0", bench.layoutAddress("api"))

	sourceAddress := bench.layoutAddress("api")
	for _, destination := range []string{
		bench.registryAddress + "/shop/api:stable",
		bench.registryAddress + "/mirror/api",
		bench.layoutAddress("usb/api"),
	} {
		copiedAddress, err := bench.Copy(t.Context(), sourceAddress, destination)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(copiedAddress, destination) || !strings.HasSuffix(copiedAddress, "@"+digest) {
			t.Errorf("expected %s to be copied to an address with the digest %s, got %s", sourceAddress, digest, copiedAddress)
		}
		sourceAddress = copiedAddress
	}

	pulledBundle, err := bench.Pull(t.Context(), sourceAddress, digest)
	if err != nil {
		t.Fatal(err)
	}
	if string(pulledBundle.JSON) != string(bundleJSON) {
		t.Fatalf("expected the same bundle.json after the copies, got %s", pulledBundle.JSON)
	}
	copiedIndex, err := layout.ImageIndexFromPath(bench.layoutPath("usb/api"))
	if err != nil {
		t.Fatal(err)
	}
	if err := validate.Index(copiedIndex); err != nil {
		t.Errorf("expected a complete copy, got %v", err)
	}
}

// go-containerregistry does not check what it reads in a layout.
func TestCopyRefusesADamagedLayout(t *testing.T) {
	for name, findDigest := range map[string]func(t *testing.T, bench *testBench, bundleDigest v1.Hash, imageDigest v1.Hash) v1.Hash{
		"the index of the bundle": func(_ *testing.T, _ *testBench, bundleDigest v1.Hash, _ v1.Hash) v1.Hash {
			return bundleDigest
		},
		"the manifest of an image": func(_ *testing.T, _ *testBench, _ v1.Hash, imageDigest v1.Hash) v1.Hash {
			return imageDigest
		},
		"a layer of an image": func(t *testing.T, bench *testBench, _ v1.Hash, imageDigest v1.Hash) v1.Hash {
			image, err := newLayoutFolder(t.Context(), bench.layoutPath("api")).readManifest(imageDigest)
			if err != nil {
				t.Fatal(err)
			}
			imageManifest, err := image.(v1.Image).Manifest()
			if err != nil {
				t.Fatal(err)
			}
			return imageManifest.Layers[0].Digest
		},
	} {
		t.Run(name, func(t *testing.T) {
			bench := newTestBench(t)
			_, digest, _ := bench.pushBundle("1.4.0", bench.layoutAddress("api"))
			bundleDigest, err := v1.NewHash(digest)
			if err != nil {
				t.Fatal(err)
			}
			bundleIndex, err := newLayoutFolder(t.Context(), bench.layoutPath("api")).readManifest(bundleDigest)
			if err != nil {
				t.Fatal(err)
			}
			bundleManifest, err := bundleIndex.(v1.ImageIndex).IndexManifest()
			if err != nil {
				t.Fatal(err)
			}
			damagedDigest := findDigest(t, bench, bundleDigest, bundleManifest.Manifests[1].Digest)

			blobPath := bench.blobPath("api", damagedDigest.String())
			content, err := os.ReadFile(blobPath)
			if err != nil {
				t.Fatal(err)
			}
			content[len(content)/2] ^= 1
			if err := os.WriteFile(blobPath, content, 0o600); err != nil {
				t.Fatal(err)
			}

			for _, destination := range []string{bench.registryAddress + "/shop/api", bench.layoutAddress("copy")} {
				_, err := bench.Copy(t.Context(), bench.layoutAddress("api"), destination)
				if err == nil || !strings.Contains(err.Error(), damagedDigest.String()) {
					t.Errorf("%s: expected an error about %s, got %v", destination, damagedDigest, err)
				}
			}
			// The registry may have received other parts of the image. It then has the
			// repository, without a tag.
			tags, err := bench.ListTags(t.Context(), bench.registryAddress+"/shop/api")
			if err == nil && len(tags) > 0 {
				t.Errorf("expected no published tag, got %v", tags)
			}
		})
	}
}

// refuseLayers has the registry refuse the blobs, but for the bundle.json.
func refuseLayers(bench *testBench, bundleJSON []byte) {
	bundleJSONPath := fmt.Sprintf("/blobs/sha256:%x", sha256.Sum256(bundleJSON))
	bench.interceptRequests(func(w http.ResponseWriter, r *http.Request) bool {
		if !strings.Contains(r.URL.Path, "/blobs/") || strings.HasSuffix(r.URL.Path, bundleJSONPath) {
			return false
		}
		w.WriteHeader(http.StatusForbidden)
		return true
	})
}

// A registry may let the index be read and not the rest.
func TestCopyWhenTheSourceRefusesTheLayers(t *testing.T) {
	bench := newTestBench(t)
	_, _, bundleJSON := bench.pushBundle("1.4.0", bench.registryAddress+"/shop/api")
	refuseLayers(bench, bundleJSON)

	_, err := bench.Copy(t.Context(), bench.registryAddress+"/shop/api:1.4.0", bench.layoutAddress("api"))
	if !errors.Is(err, errdefs.ErrPrecondition) || !strings.Contains(err.Error(), "docker login "+bench.registryHost()) {
		t.Errorf("expected an error that asks for a login, got %v", err)
	}
	tags, err := bench.ListTags(t.Context(), bench.layoutAddress("api"))
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) > 0 {
		t.Errorf("expected no tag, got %v", tags)
	}
}

// The error of a copy between two registries names the one that refused.
func TestCopyNamesTheRegistryThatRefuses(t *testing.T) {
	sourceBench := newTestBench(t)
	destinationBench := newTestBench(t)
	_, _, bundleJSON := sourceBench.pushBundle("1.4.0", sourceBench.registryAddress+"/shop/api")

	for name, refusingBench := range map[string]*testBench{
		"the source":      sourceBench,
		"the destination": destinationBench,
	} {
		t.Run(name, func(t *testing.T) {
			sourceBench.interceptRequests(nil)
			destinationBench.interceptRequests(nil)
			refuseLayers(refusingBench, bundleJSON)

			_, err := sourceBench.Copy(t.Context(), sourceBench.registryAddress+"/shop/api:1.4.0", destinationBench.registryAddress+"/shop/api")
			if !errors.Is(err, errdefs.ErrPrecondition) {
				t.Fatalf("expected errdefs.ErrPrecondition, got %v", err)
			}
			if !strings.HasPrefix(err.Error(), refusingBench.registryAddress+"/shop/api") {
				t.Errorf("expected an error about %s, got %v", refusingBench.registryAddress, err)
			}
			if !strings.Contains(err.Error(), "docker login "+refusingBench.registryHost()+" ") {
				t.Errorf("expected an error that asks for a login to %s, got %v", refusingBench.registryHost(), err)
			}
		})
	}
}

func TestCopyWhenCanceled(t *testing.T) {
	bench := newTestBench(t)
	bench.pushBundle("1.4.0", bench.layoutAddress("api"))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, destination := range []string{bench.registryAddress + "/shop/api", bench.layoutAddress("copy")} {
		_, err := bench.Copy(ctx, bench.layoutAddress("api"), destination)
		if !errors.Is(err, context.Canceled) {
			t.Errorf("%s: expected context.Canceled, got %v", destination, err)
		}
	}
}
