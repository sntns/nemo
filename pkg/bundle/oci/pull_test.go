package oci

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	cnab "github.com/cnabio/cnab-go/bundle"
	"github.com/cnabio/cnab-to-oci/converter"
	"github.com/cnabio/cnab-to-oci/relocation"
	"github.com/cnabio/cnab-to-oci/remotes"
	"github.com/distribution/reference"
	"github.com/docker/cli/cli/config/configfile"
	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/match"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/partial"
	"github.com/google/go-containerregistry/pkg/v1/random"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/types"

	"github.com/sntns/nemo/pkg/errdefs"
)

func TestPullByDigestWhenTheTagMoved(t *testing.T) {
	bench := newTestBench(t)
	for name, destination := range bench.destinations() {
		t.Run(name, func(t *testing.T) {
			_, firstDigest, _ := bench.pushBundle("1.4.0", destination+":stable")
			_, secondDigest, _ := bench.pushBundle("1.5.0", destination+":stable")
			for givenDigest, expectedDigest := range map[string]string{
				"":           secondDigest,
				firstDigest:  firstDigest,
				secondDigest: secondDigest,
			} {
				pulledBundle, err := bench.Pull(t.Context(), destination+":stable", givenDigest)
				if err != nil {
					t.Fatal(err)
				}
				if pulledBundle.Digest != expectedDigest {
					t.Errorf("%q: expected the digest %s, got %s", givenDigest, expectedDigest, pulledBundle.Digest)
				}
			}

			unknownDigest := "sha256:" + strings.Repeat("a", 64)
			_, err := bench.Pull(t.Context(), destination+":stable", unknownDigest)
			if !errors.Is(err, errdefs.ErrNotFound) {
				t.Errorf("expected errdefs.ErrNotFound for an unknown digest, got %v", err)
			}
		})
	}
}

// go-containerregistry checks what comes from a registry.
func TestPullRefusesWhatTheRegistryChanged(t *testing.T) {
	bench := newTestBench(t)
	_, digest, bundleJSON := bench.pushBundle("1.4.0", bench.registryAddress+"/shop/api")
	for name, changedPath := range map[string]string{
		"the index":       "/manifests/" + digest,
		"the bundle.json": fmt.Sprintf("/blobs/sha256:%x", sha256.Sum256(bundleJSON)),
	} {
		t.Run(name, func(t *testing.T) {
			bench.interceptRequests(func(w http.ResponseWriter, r *http.Request) bool {
				if !strings.HasSuffix(r.URL.Path, changedPath) {
					return false
				}
				w.Header().Set("Content-Type", string(types.OCIImageIndex))
				_, _ = w.Write(bytes.Replace(bundleJSON, []byte("1.4.0"), []byte("6.6.6"), 1))
				return true
			})
			pulledBundle, err := bench.Pull(t.Context(), bench.registryAddress+"/shop/api", digest)
			if err == nil || !strings.Contains(err.Error(), "sha256") {
				t.Errorf("expected an error about the digest, got %s, %v", pulledBundle.JSON, err)
			}
		})
	}
}

// Porter writes its bundles with cnab-to-oci.
func TestPullABundleOfPorter(t *testing.T) {
	bench := newTestBench(t)
	repository, err := reference.ParseNormalizedNamed(bench.registryHost() + "/porter/hello")
	if err != nil {
		t.Fatal(err)
	}
	taggedRepository, err := reference.WithTag(repository, "v0.1.1")
	if err != nil {
		t.Fatal(err)
	}

	installerImage, err := random.Image(64, 1)
	if err != nil {
		t.Fatal(err)
	}
	installer, err := partial.Descriptor(installerImage)
	if err != nil {
		t.Fatal(err)
	}
	installerAddress := repository.Name() + "@" + installer.Digest.String()
	installerReference, err := name.NewDigest(installerAddress)
	if err != nil {
		t.Fatal(err)
	}
	if err := remote.Write(installerReference, installerImage); err != nil {
		t.Fatal(err)
	}

	document := &cnab.Bundle{
		SchemaVersion: "1.0.1",
		Name:          "hello",
		Version:       "0.1.1",
		Keywords:      []string{"porter"},
		InvocationImages: []cnab.InvocationImage{
			{
				BaseImage: cnab.BaseImage{
					ImageType: "docker",
					Image:     "getporter/hello-installer:v0.1.1",
					Digest:    installer.Digest.String(),
					Size:      uint64(installer.Size),
					MediaType: string(installer.MediaType),
				},
			},
		},
		Custom: map[string]any{"sh.porter": map[string]any{"manifest": "bmFtZTogaGVsbG8="}},
	}
	documentJSON, err := document.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	images := map[string]string{"getporter/hello-installer:v0.1.1": installerAddress}
	resolver := remotes.CreateResolver(configfile.New(""))
	pushedDescriptor, err := remotes.Push(t.Context(), document, relocation.ImageRelocationMap(images), taggedRepository, resolver, true)
	if err != nil {
		t.Fatal(err)
	}

	pulledBundle, err := bench.Pull(t.Context(), "docker://"+taggedRepository.String(), "")
	if err != nil {
		t.Fatal(err)
	}
	if pulledBundle.Digest != pushedDescriptor.Digest.String() {
		t.Errorf("expected the digest %s, got %s", pushedDescriptor.Digest, pulledBundle.Digest)
	}
	if string(pulledBundle.JSON) != string(documentJSON) {
		t.Errorf("expected the bundle.json %s, got %s", documentJSON, pulledBundle.JSON)
	}
	if !maps.Equal(pulledBundle.Images, images) {
		t.Errorf("expected the images %v, got %v", images, pulledBundle.Images)
	}

	copiedAddress, err := bench.Copy(t.Context(), "docker://"+taggedRepository.String(), bench.layoutAddress("hello"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(copiedAddress, "hello.oci:0.1.1@"+pushedDescriptor.Digest.String()) {
		t.Errorf("expected the tag and the digest of the bundle in the address of the copy, got %s", copiedAddress)
	}
}

// Porter reads bundles with cnab-to-oci.
func TestPorterPullsABundle(t *testing.T) {
	bench := newTestBench(t)
	address, digest, bundleJSON := bench.pushBundle("1.4.0", bench.registryAddress+"/shop/api")
	bundleReference, err := reference.ParseNormalizedNamed(strings.TrimPrefix(address, "docker://"))
	if err != nil {
		t.Fatal(err)
	}

	resolver := remotes.CreateResolver(configfile.New(""))
	document, images, pulledDigest, err := remotes.Pull(t.Context(), bundleReference, resolver)
	if err != nil {
		t.Fatal(err)
	}
	documentJSON, err := document.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if string(documentJSON) != string(bundleJSON) {
		t.Errorf("expected the bundle.json %s, got %s", bundleJSON, documentJSON)
	}
	if pulledDigest.String() != digest {
		t.Errorf("expected the digest %s, got %s", digest, pulledDigest)
	}
	if len(images) != 2 {
		t.Errorf("expected two images, got %v", images)
	}
}

func TestPullABundleJSON(t *testing.T) {
	bench := newTestBench(t)
	bundleJSON, _ := bench.buildBundle("1.4.0")
	// It is read byte for byte, however it is written.
	var indentedJSON bytes.Buffer
	if err := json.Indent(&indentedJSON, bundleJSON, "", "\t"); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(bench.folder, "bundle.json")
	if err := os.WriteFile(file, indentedJSON.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	pulledBundle, err := bench.Pull(t.Context(), file, "")
	if err != nil {
		t.Fatal(err)
	}
	if string(pulledBundle.JSON) != indentedJSON.String() {
		t.Errorf("expected the content of the file, got %s", pulledBundle.JSON)
	}
	if !strings.HasPrefix(pulledBundle.Digest, "sha256:") {
		t.Errorf("expected a sha256 digest, got %s", pulledBundle.Digest)
	}
	gillImage, err := bench.ResolveImage(t.Context(), bench.layoutAddress("gill"))
	if err != nil {
		t.Fatal(err)
	}
	if pulledBundle.Images["gill:dev"] != "gill@"+gillImage.Digest {
		t.Errorf("expected the digest of the image of gill, got %v", pulledBundle.Images)
	}

	pulledAgain, err := bench.Pull(t.Context(), file, pulledBundle.Digest)
	if err != nil {
		t.Fatal(err)
	}
	if pulledAgain.Digest != pulledBundle.Digest {
		t.Errorf("expected the same digest at the second pull, got %s", pulledAgain.Digest)
	}

	if err := os.WriteFile(file, append(indentedJSON.Bytes(), '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := bench.Pull(t.Context(), file, pulledBundle.Digest); !errors.Is(err, errdefs.ErrNotFound) {
		t.Errorf("expected errdefs.ErrNotFound for the digest of the former file, got %v", err)
	}
	_, err = bench.Copy(t.Context(), file, bench.registryAddress+"/shop/api")
	if !errors.Is(err, errdefs.ErrInvalid) || !strings.Contains(err.Error(), "is a bundle.json without its images") {
		t.Errorf("expected an error about the missing images, got %v", err)
	}
}

// The index and the bundle.json both say which image is which.
func TestPullRefusesAnIndexThatContradictsItsBundle(t *testing.T) {
	bench := newTestBench(t)
	_, digest, bundleJSON := bench.pushBundle("1.4.0", bench.layoutAddress("honest"))
	honestManifest, err := newLayoutFolder(t.Context(), bench.layoutPath("honest")).findManifest("", digest)
	if err != nil {
		t.Fatal(err)
	}

	document, err := cnab.Unmarshal(bundleJSON)
	if err != nil {
		t.Fatal(err)
	}
	serverImage := document.Images["server"]
	serverImage.Digest = "sha256:" + strings.Repeat("a", 64)
	document.Images["server"] = serverImage
	preparedConfig, err := converter.PrepareForPush(document)
	if err != nil {
		t.Fatal(err)
	}
	configImage, err := partial.CompressedToImage(bundleConfigImage{preparedConfig})
	if err != nil {
		t.Fatal(err)
	}

	isConfig := match.Annotation(converter.CNABDescriptorTypeAnnotation, converter.CNABDescriptorTypeConfig)
	indexWithoutConfig := mutate.RemoveManifests(honestManifest.(v1.ImageIndex), isConfig)
	contradictoryIndex := mutate.AppendManifests(indexWithoutConfig, mutate.IndexAddendum{
		Add: configImage,
		Descriptor: v1.Descriptor{
			Annotations: map[string]string{converter.CNABDescriptorTypeAnnotation: converter.CNABDescriptorTypeConfig},
		},
	})
	if err := newLayoutFolder(t.Context(), bench.layoutPath("contradictory")).writeIndex(contradictoryIndex, "1.4.0"); err != nil {
		t.Fatal(err)
	}

	_, pullError := bench.Pull(t.Context(), bench.layoutAddress("contradictory"), "")
	_, copyError := bench.Copy(t.Context(), bench.layoutAddress("contradictory"), bench.registryAddress+"/shop/api")
	for operation, err := range map[string]error{
		"a pull": pullError,
		"a copy": copyError,
	} {
		if !errors.Is(err, errdefs.ErrIntegrity) || !strings.Contains(err.Error(), "server:dev") {
			t.Errorf("%s: expected errdefs.ErrIntegrity about server:dev, got %v", operation, err)
		}
	}
}

// Anyone may write an index.
func TestPullRefusesAnInvalidIndex(t *testing.T) {
	const configManifest = `{"mediaType": "application/vnd.oci.image.manifest.v1+json", "size": 2, "annotations": {"io.cnab.manifest.type": "config"}, "digest": "DIGEST"}`
	const configIndex = `{"mediaType": "application/vnd.oci.image.index.v1+json", "size": 2, "annotations": {"io.cnab.manifest.type": "config"}, "digest": "DIGEST"}`
	unknownDigest := "sha256:" + strings.Repeat("a", 64)

	for name, manifests := range map[string]string{
		"a digest that is none":          strings.Replace(configManifest, "DIGEST", "nonsense", 1),
		"no digest":                      strings.Replace(configManifest, "DIGEST", "", 1),
		"a path for a digest":            strings.Replace(configManifest, "DIGEST", "sha256:../../../../etc/passwd", 1),
		"a bundle.json that is nowhere":  strings.Replace(configManifest, "DIGEST", unknownDigest, 1),
		"an index in place of the image": strings.Replace(configIndex, "DIGEST", unknownDigest, 1),
		"no manifest":                    "",
	} {
		t.Run(name, func(t *testing.T) {
			bench := newTestBench(t)
			index := []byte(`{"schemaVersion": 2, "mediaType": "application/vnd.oci.image.index.v1+json", "manifests": [` + manifests + `]}`)
			digest := fmt.Sprintf("sha256:%x", sha256.Sum256(index))

			bench.interceptRequests(func(w http.ResponseWriter, r *http.Request) bool {
				if !strings.HasSuffix(r.URL.Path, "/manifests/1.0.0") {
					return false
				}
				w.Header().Set("Content-Type", string(types.OCIImageIndex))
				_, _ = w.Write(index)
				return true
			})
			blobPath := bench.blobPath("odd", digest)
			if err := os.MkdirAll(filepath.Dir(blobPath), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(blobPath, index, 0o600); err != nil {
				t.Fatal(err)
			}

			for _, address := range []string{
				bench.registryAddress + "/shop/odd:1.0.0",
				bench.layoutAddress("odd") + "@" + digest,
			} {
				pulledBundle, err := bench.Pull(t.Context(), address, "")
				if err == nil || !strings.HasPrefix(err.Error(), address+": ") {
					t.Errorf("%s: expected an error that starts with the address, got %+v, %v", address, pulledBundle, err)
				}
			}
		})
	}
}

func TestPullErrors(t *testing.T) {
	bench := newTestBench(t)
	bench.pushBundle("1.4.0", bench.layoutAddress("both"))
	bench.pushBundle("1.5.0", bench.layoutAddress("both"))
	if _, err := bench.writeBundle(t.Context(), empty.Index, "1.0.0", bench.registryAddress+"/shop/none", nil); err != nil {
		t.Fatal(err)
	}
	image, err := random.Image(64, 1)
	if err != nil {
		t.Fatal(err)
	}
	imageReference, err := name.ParseReference(bench.registryHost() + "/shop/server:1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if err := remote.Write(imageReference, image); err != nil {
		t.Fatal(err)
	}

	for name, test := range map[string]struct {
		address       string
		expectedKind  error
		expectedError string
	}{
		"nothing in the registry": {
			address:       bench.registryAddress + "/shop/api:9.9.9",
			expectedKind:  errdefs.ErrNotFound,
			expectedError: "not found in the registry",
		},
		"an image of a registry": {
			address:       bench.registryAddress + "/shop/server:1.0.0",
			expectedKind:  errdefs.ErrInvalid,
			expectedError: "this is an image, not a bundle",
		},
		"an empty index of a registry": {
			address:       bench.registryAddress + "/shop/none:1.0.0",
			expectedKind:  errdefs.ErrInvalid,
			expectedError: "this is an image, not a bundle",
		},
		"an image of a layout": {
			address:       bench.layoutAddress("server"),
			expectedKind:  errdefs.ErrInvalid,
			expectedError: "this is an image, not a bundle",
		},
		"a layout of two bundles": {
			address:       bench.layoutAddress("both"),
			expectedKind:  errdefs.ErrInvalid,
			expectedError: "the OCI layout contains 2 manifests: choose one with oci:PATH:TAG (tags: 1.4.0, 1.5.0)",
		},
		"a tag that the layout does not have": {
			address:       bench.layoutAddress("both") + ":1.6.0",
			expectedKind:  errdefs.ErrNotFound,
			expectedError: "tag 1.6.0 not found in the OCI layout",
		},
		"a digest that is none": {
			address:       bench.layoutAddress("both") + "@sha256:abc",
			expectedKind:  errdefs.ErrInvalid,
			expectedError: "sha256:abc",
		},
		"no layout": {
			address:       bench.layoutAddress("nowhere"),
			expectedKind:  errdefs.ErrNotFound,
			expectedError: "open " + bench.layoutPath("nowhere"),
		},
		"no bundle.json": {
			address:       filepath.Join(bench.folder, "bundle.json"),
			expectedKind:  errdefs.ErrNotFound,
			expectedError: "this file does not exist",
		},
		"a layout without oci:": {
			address:       bench.layoutPath("both"),
			expectedKind:  errdefs.ErrInvalid,
			expectedError: "this is a folder, not a bundle.json: for an OCI layout, write oci:" + bench.layoutPath("both"),
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := bench.Pull(t.Context(), test.address, "")
			if !errors.Is(err, test.expectedKind) {
				t.Fatalf("expected %v, got %v", test.expectedKind, err)
			}
			if !strings.HasPrefix(err.Error(), test.address+": ") || !strings.Contains(err.Error(), test.expectedError) {
				t.Errorf("expected the error %q, got %v", test.expectedError, err)
			}
		})
	}
}

// Reading a device or a pipe may never end.
func TestPullRefusesAFileThatIsNotRegular(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the devices of Windows have no path")
	}
	bench := newTestBench(t)
	_, err := bench.Pull(t.Context(), "/dev/zero", "")
	if !errors.Is(err, errdefs.ErrInvalid) || !strings.Contains(err.Error(), "this is not a regular file") {
		t.Errorf("expected the device refused, got %v", err)
	}
}

// The registry has no bundle to give: it does not answer, or it says that it is broken.
func TestPullWhenTheRegistryDoesNotAnswer(t *testing.T) {
	stoppedServer := httptest.NewServer(http.NotFoundHandler())
	stoppedHost := strings.TrimPrefix(stoppedServer.URL, "http://")
	stoppedServer.Close()
	brokenServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(brokenServer.Close)

	for name, host := range map[string]string{
		"stopped":      stoppedHost,
		"unknown name": "registry.invalid",
		"broken":       strings.TrimPrefix(brokenServer.URL, "http://"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			address := "docker://" + host + "/shop/api:1.4.0"
			_, err := Open(authn.NewMultiKeychain()).Pull(t.Context(), address, "")
			if !errors.Is(err, errdefs.ErrUnavailable) {
				t.Errorf("expected an ErrUnavailable, got %v", err)
			}
			if err != nil && !strings.Contains(err.Error(), address+": the registry does not answer") {
				t.Errorf("expected the address and what happened, got %v", err)
			}
		})
	}
}

// The user stops the command: the registry is not to blame.
func TestPullCanceled(t *testing.T) {
	bench := newTestBench(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := bench.Pull(ctx, bench.registryAddress+"/shop/api:1.4.0", "")
	if !errors.Is(err, context.Canceled) {
		t.Errorf("expected a canceled context, got %v", err)
	}
	if errors.Is(err, errdefs.ErrUnavailable) {
		t.Errorf("expected no ErrUnavailable, got %v", err)
	}
}

// Something answered, and nobody reads the bundle of the records instead: the user has a
// certificate to repair.
func TestPullWithRefusedCertificate(t *testing.T) {
	server := httptest.NewUnstartedServer(http.NotFoundHandler())
	server.TLS = &tls.Config{ClientAuth: tls.RequireAnyClientCert}
	server.StartTLS()
	t.Cleanup(server.Close)

	trustingClient := server.Client()
	_, refusedClientError := trustingClient.Get(server.URL)
	_, refusedServerError := http.Get(server.URL)
	for name, err := range map[string]error{
		"client": refusedClientError,
		"server": refusedServerError,
	} {
		if err == nil || isRegistryUnavailable(err) {
			t.Errorf("%s: expected an error of a registry that is there, got %v", name, err)
		}
	}
}
