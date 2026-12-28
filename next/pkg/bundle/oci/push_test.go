package oci

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sntns/nemo/next/pkg/bundle"
	"github.com/sntns/nemo/next/pkg/errdefs"
)

func TestPush(t *testing.T) {
	bench := newTestBench(t)
	for name, destination := range bench.destinations() {
		t.Run(name, func(t *testing.T) {
			pushedAddress, digest, bundleJSON := bench.pushBundle("1.4.0", destination)
			if pushedAddress != destination+":1.4.0@"+digest {
				t.Errorf("expected the address %s, got %s", destination+":1.4.0@"+digest, pushedAddress)
			}

			for _, address := range []string{destination + ":1.4.0", pushedAddress} {
				pulledBundle, err := bench.Pull(t.Context(), address, "")
				if err != nil {
					t.Fatal(err)
				}
				if pulledBundle.Address != address {
					t.Errorf("expected the address %s, got %s", address, pulledBundle.Address)
				}
				if pulledBundle.Digest != digest {
					t.Errorf("%s: expected the digest %s, got %s", address, digest, pulledBundle.Digest)
				}
				if string(pulledBundle.JSON) != string(bundleJSON) {
					t.Errorf("%s: expected\n%s\ngot\n%s", address, bundleJSON, pulledBundle.JSON)
				}

				for _, imageName := range []string{"gill", "server"} {
					builtImage, err := bench.ResolveImage(t.Context(), bench.layoutAddress(imageName))
					if err != nil {
						t.Fatal(err)
					}
					pushedImage, err := bench.ResolveImage(t.Context(), pulledBundle.Images[imageName+":dev"])
					if err != nil {
						t.Fatal(err)
					}
					expectedImage := bundle.ImageDescriptor{
						Address:   strings.TrimPrefix(destination, "docker://") + "@" + builtImage.Digest,
						Digest:    builtImage.Digest,
						Size:      builtImage.Size,
						MediaType: builtImage.MediaType,
					}
					if pushedImage != expectedImage {
						t.Errorf("%s: expected %+v, got %+v", imageName, expectedImage, pushedImage)
					}
				}
			}

			tags, err := bench.ListTags(t.Context(), destination)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(tags, []string{"1.4.0"}) {
				t.Errorf("expected only the tag 1.4.0, got %v", tags)
			}
		})
	}
}

// The blobs that the registry has are not sent again: they may even be gone here.
func TestPushSendsOnlyWhatIsMissing(t *testing.T) {
	bench := newTestBench(t)
	bench.pushBundle("1.4.0", bench.registryAddress+"/shop/api")
	bench.requests = nil

	bench.pushBundle("1.4.0", bench.registryAddress+"/shop/api")
	bench.pushBundle("1.4.0", bench.registryAddress+"/shop/api:stable")

	var writeRequests []string
	for _, request := range bench.requests {
		if !strings.HasPrefix(request, "GET ") && !strings.HasPrefix(request, "HEAD ") {
			writeRequests = append(writeRequests, request)
		}
	}
	if !slices.Equal(writeRequests, []string{"PUT /v2/shop/api/manifests/stable"}) {
		t.Errorf("expected only a request for the new tag, got %v", writeRequests)
	}
}

// A nemo that was killed may have left a part of a file: go-containerregistry
// takes it for the whole.
func TestPushRepairsALayout(t *testing.T) {
	bench := newTestBench(t)
	_, bundleDigest, bundleJSON := bench.pushBundle("1.4.0", bench.layoutAddress("api"))
	serverImage, err := bench.ResolveImage(t.Context(), bench.layoutAddress("server"))
	if err != nil {
		t.Fatal(err)
	}

	for name, truncatedDigest := range map[string]string{
		"the bundle.json":         fmt.Sprintf("sha256:%x", sha256.Sum256(bundleJSON)),
		"the manifest of server":  serverImage.Digest,
		"the index of the bundle": bundleDigest,
	} {
		t.Run(name, func(t *testing.T) {
			if err := os.Truncate(bench.blobPath("api", truncatedDigest), 10); err != nil {
				t.Fatal(err)
			}
			bench.pushBundle("1.4.0", bench.layoutAddress("api"))

			if _, err := bench.Pull(t.Context(), bench.layoutAddress("api"), bundleDigest); err != nil {
				t.Errorf("expected a bundle that can be pulled, got %v", err)
			}
			copyAddress := "oci:" + filepath.Join(t.TempDir(), "copy.oci")
			if _, err := bench.Copy(t.Context(), bench.layoutAddress("api"), copyAddress); err != nil {
				t.Errorf("expected a bundle that can be copied, got %v", err)
			}
		})
	}
}

// The folder of someone else may lead to a file of ours.
func TestPushRefusesALayoutWithALink(t *testing.T) {
	for _, linkName := range []string{"oci-layout", "index.json", "blobs", "blobs/sha256"} {
		t.Run(linkName, func(t *testing.T) {
			bench := newTestBench(t)
			ourFile := filepath.Join(bench.folder, "ours")
			if err := os.WriteFile(ourFile, []byte("ours"), 0o600); err != nil {
				t.Fatal(err)
			}
			link := filepath.Join(bench.layoutPath("theirs"), linkName)
			if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(ourFile, link); err != nil {
				t.Fatal(err)
			}

			bundleJSON, images := bench.buildBundle("1.4.0")
			_, err := bench.Push(t.Context(), bundleJSON, images, bench.layoutAddress("theirs"))
			if err == nil || !strings.Contains(err.Error(), linkName+" is a symbolic link") {
				t.Errorf("expected an error about the link, got %v", err)
			}
			content, err := os.ReadFile(ourFile)
			if err != nil {
				t.Fatal(err)
			}
			if string(content) != "ours" {
				t.Errorf("expected the file of the link not to change, got %q", content)
			}
		})
	}
}

// go-containerregistry writes the index of the bundle in the file of the link.
func TestPushRefusesALayoutWithALinkedBlob(t *testing.T) {
	bench := newTestBench(t)
	_, bundleDigest, bundleJSON := bench.pushBundle("1.4.0", bench.layoutAddress("theirs"))
	serverImage, err := bench.ResolveImage(t.Context(), bench.layoutAddress("server"))
	if err != nil {
		t.Fatal(err)
	}

	for name, linkedDigest := range map[string]string{
		"the index of the bundle": bundleDigest,
		"the bundle.json":         fmt.Sprintf("sha256:%x", sha256.Sum256(bundleJSON)),
		"the manifest of server":  serverImage.Digest,
	} {
		t.Run(name, func(t *testing.T) {
			ourFile := filepath.Join(t.TempDir(), "ours")
			if err := os.WriteFile(ourFile, []byte("ours"), 0o600); err != nil {
				t.Fatal(err)
			}
			link := bench.blobPath("theirs", linkedDigest)
			if err := os.Remove(link); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(ourFile, link); err != nil {
				t.Fatal(err)
			}

			newBundleJSON, images := bench.buildBundle("1.4.0")
			_, err := bench.Push(t.Context(), newBundleJSON, images, bench.layoutAddress("theirs"))
			if err == nil || !strings.Contains(err.Error(), "is a symbolic link") {
				t.Errorf("expected an error about the link, got %v", err)
			}
			content, err := os.ReadFile(ourFile)
			if err != nil {
				t.Fatal(err)
			}
			if string(content) != "ours" {
				t.Errorf("expected the file of the link not to change, got %q", content)
			}

			// The next case needs a complete layout.
			if err := os.Remove(link); err != nil {
				t.Fatal(err)
			}
			bench.pushBundle("1.4.0", bench.layoutAddress("theirs"))
		})
	}
}

// If nemo wrote in index.json, a kill would leave a part of it, without its tags.
// Here, the file that was opened before the push does not change.
func TestPushReplacesTheIndexFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not replace a file that is open")
	}
	bench := newTestBench(t)
	bench.pushBundle("1.4.0", bench.layoutAddress("api"))
	indexPath := filepath.Join(bench.layoutPath("api"), "index.json")
	contentBefore, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	indexFile, err := os.Open(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	defer indexFile.Close()

	bench.pushBundle("1.5.0", bench.layoutAddress("api"))

	content, err := io.ReadAll(indexFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != string(contentBefore) {
		t.Errorf("expected the former file unchanged, got %s", content)
	}
	tags, err := bench.ListTags(t.Context(), bench.layoutAddress("api"))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(tags, []string{"1.4.0", "1.5.0"}) {
		t.Errorf("expected the tags 1.4.0 and 1.5.0, got %v", tags)
	}
}

// Windows refuses to replace a file that another program reads.
func TestPushWhileAnotherReadsTheIndexFile(t *testing.T) {
	bench := newTestBench(t)
	bench.pushBundle("1.4.0", bench.layoutAddress("api"))
	reader, err := os.Open(filepath.Join(bench.layoutPath("api"), "index.json"))
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(200*time.Millisecond, func() { reader.Close() })

	bench.pushBundle("1.5.0", bench.layoutAddress("api"))
}

// The version of a bundle is what its author wrote.
func TestPushRefusesAVersionThatIsNoTag(t *testing.T) {
	bench := newTestBench(t)
	bundleJSON, images := bench.buildBundle("1/../../x\nsecond line")
	for name, destination := range bench.destinations() {
		t.Run(name, func(t *testing.T) {
			address, err := bench.Push(t.Context(), bundleJSON, images, destination)
			if !errors.Is(err, errdefs.ErrInvalid) || strings.Contains(address, "\n") {
				t.Errorf("expected errdefs.ErrInvalid for an address on one line, got %q, %v", address, err)
			}
		})
	}
}

func TestPushRefusesAnInvalidAddress(t *testing.T) {
	bench := newTestBench(t)
	bundleJSON, images := bench.buildBundle("1.4.0")
	for name, address := range map[string]string{
		"a path":   filepath.Join(bench.folder, "api"),
		"a digest": bench.registryAddress + "/shop/api@sha256:" + strings.Repeat("a", 64),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := bench.Push(t.Context(), bundleJSON, images, address)
			if !errors.Is(err, errdefs.ErrInvalid) || !strings.Contains(err.Error(), "expected docker://REPOSITORY[:TAG] or oci:PATH[:TAG]") {
				t.Errorf("expected an error with the possible destinations, got %v", err)
			}
		})
	}
}

func TestPushRefusesAnotherImageThanTheBuild(t *testing.T) {
	bench := newTestBench(t)
	bench.writeRandomImage("other")

	t.Run("an image that was built again", func(t *testing.T) {
		bundleJSON, images := bench.buildBundle("1.4.0")
		images["server:dev"] = bench.layoutAddress("other")
		_, err := bench.Push(t.Context(), bundleJSON, images, bench.registryAddress+"/shop/api")
		if !errors.Is(err, errdefs.ErrConflict) || !strings.Contains(err.Error(), "build the bundle again") {
			t.Errorf("expected an error that asks for another build, got %v", err)
		}
	})

	t.Run("an image without an address", func(t *testing.T) {
		bundleJSON, images := bench.buildBundle("1.4.0")
		delete(images, "server:dev")
		_, err := bench.Push(t.Context(), bundleJSON, images, bench.registryAddress+"/shop/api")
		if !errors.Is(err, errdefs.ErrInvalid) || !strings.Contains(err.Error(), "server:dev") {
			t.Errorf("expected an error about server:dev, got %v", err)
		}
	})
}
