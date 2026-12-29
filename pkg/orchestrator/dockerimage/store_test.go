package dockerimage_test

import (
	"archive/tar"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/distribution/reference"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/api/types/system"
	"github.com/moby/moby/client"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/sntns/nemo/pkg/docker"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/orchestrator/dockerimage"
	"github.com/sntns/nemo/pkg/orchestrator/orchestratortest"
	"github.com/sntns/nemo/pkg/target"
)

// imageDocker is a Docker that keeps images in one of its two stores.
type imageDocker struct {
	mutex sync.Mutex
	// isLegacyStore says that the ID of an image is the digest of its config, and
	// that the digest of an image that was loaded is not known.
	isLegacyStore bool
	// tags are the IDs of the images, by tag.
	tags map[string]string
	// pulledNames are the IDs of the images that were pulled, by name@digest.
	pulledNames map[string]string
	// manifests are what containerd's store says of the platforms of an image, by
	// the ID of the image.
	manifests map[string][]image.ManifestSummary
	// loadCount is how many archives were loaded.
	loadCount int
	// containers are those of the images that are in use.
	containers []container.Summary
	// isRemovingAnotherImage says that another image loses its content while Docker
	// lists the images. Docker reads the content of those that it lists.
	isRemovingAnotherImage bool
}

func (fake *imageDocker) ServeHTTP(response http.ResponseWriter, request *http.Request) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	response.Header().Set("Api-Version", "1.57")
	response.Header().Set("Content-Type", "application/json")
	_, path, _ := strings.Cut(strings.TrimPrefix(request.URL.Path, "/"), "/")
	switch {
	case path == "version":
		_ = json.NewEncoder(response).Encode(system.VersionResponse{Os: "linux", Arch: "arm64"})
	case path == "containers/json":
		_ = json.NewEncoder(response).Encode(fake.containers)
	case path == "images/json":
		var filters struct{ Reference map[string]bool }
		_ = json.Unmarshal([]byte(request.URL.Query().Get("filters")), &filters)
		if fake.isRemovingAnotherImage && len(filters.Reference) == 0 {
			response.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(response).Encode(map[string]string{"message": "content digest sha256:2c29: not found"})
			return
		}
		images := map[string]*image.Summary{}
		for _, tag := range slices.Sorted(maps.Keys(fake.tags)) {
			if !matchesReference(tag, filters.Reference) {
				continue
			}
			imageID := fake.tags[tag]
			if images[imageID] == nil {
				images[imageID] = &image.Summary{ID: imageID}
			}
			images[imageID].RepoTags = append(images[imageID].RepoTags, tag)
		}
		for name, imageID := range fake.pulledNames {
			if !matchesReference(name, filters.Reference) {
				continue
			}
			if images[imageID] == nil {
				images[imageID] = &image.Summary{ID: imageID}
			}
			images[imageID].RepoDigests = append(images[imageID].RepoDigests, name)
		}
		if request.URL.Query().Get("manifests") == "1" {
			for imageID := range images {
				images[imageID].Manifests = fake.manifests[imageID]
			}
		}
		_ = json.NewEncoder(response).Encode(slices.Collect(maps.Values(images)))
	case request.Method == http.MethodGet && strings.HasPrefix(path, "images/"):
		imageID, _ := url.PathUnescape(strings.TrimSuffix(strings.TrimPrefix(path, "images/"), "/json"))
		inspectedImage := image.InspectResponse{ID: imageID}
		for tag, taggedID := range fake.tags {
			if taggedID == imageID {
				inspectedImage.RepoTags = append(inspectedImage.RepoTags, tag)
			}
		}
		for name, pulledID := range fake.pulledNames {
			if pulledID == imageID {
				inspectedImage.RepoDigests = append(inspectedImage.RepoDigests, name)
			}
		}
		if len(inspectedImage.RepoTags)+len(inspectedImage.RepoDigests) == 0 {
			response.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(response).Encode(map[string]string{"message": "No such image"})
			return
		}
		_ = json.NewEncoder(response).Encode(inspectedImage)
	case path == "images/load":
		fake.loadCount++
		tag, imageID, err := fake.readArchive(request.Body)
		if err != nil {
			response.WriteHeader(http.StatusInternalServerError)
			return
		}
		fake.tags[tag] = imageID
	case request.Method == http.MethodPost && strings.HasSuffix(path, "/tag"):
		query := request.URL.Query()
		imageID, _ := url.PathUnescape(strings.TrimSuffix(strings.TrimPrefix(path, "images/"), "/tag"))
		fake.tags[query.Get("repo")+":"+query.Get("tag")] = imageID
	case request.Method == http.MethodDelete:
		name, _ := url.PathUnescape(strings.TrimPrefix(path, "images/"))
		if len(fake.containers) > 0 {
			response.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(response).Encode(map[string]string{"message": "image is being used"})
			return
		}
		if _, exists := fake.tags[name]; !exists {
			response.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(response).Encode(map[string]string{"message": "No such image"})
			return
		}
		delete(fake.tags, name)
		_, _ = response.Write([]byte("[]"))
	}
}

// matchesReference reports whether the filter "reference" of a list keeps an image. Docker
// compares each pattern with the short name of the image: server, for
// docker.io/library/server.
func matchesReference(tag string, patterns map[string]bool) bool {
	namedImage, err := reference.ParseNormalizedNamed(tag)
	if err != nil {
		return false
	}
	for pattern := range patterns {
		isMatch, err := reference.FamiliarMatch(pattern, namedImage)
		if err == nil && isMatch {
			return true
		}
	}
	return len(patterns) == 0
}

// readArchive returns the tag of the image of an archive, and the ID that the
// store gives it. It makes the manifests of the archive available.
func (fake *imageDocker) readArchive(content io.Reader) (tag, imageID string, err error) {
	archive := tar.NewReader(content)
	files := map[string][]byte{}
	for {
		header, err := archive.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", "", err
		}
		files[header.Name], err = io.ReadAll(archive)
		if err != nil {
			return "", "", err
		}
	}
	for _, manifests := range fake.manifests {
		for i := range manifests {
			_, isInArchive := files["blobs/sha256/"+strings.TrimPrefix(manifests[i].ID, "sha256:")]
			manifests[i].Available = manifests[i].Available || isInArchive
		}
	}
	var index ocispec.Index
	if err := json.Unmarshal(files["index.json"], &index); err != nil {
		return "", "", err
	}
	var savedImages []struct {
		Config   string
		RepoTags []string
	}
	if err := json.Unmarshal(files["manifest.json"], &savedImages); err != nil {
		return "", "", err
	}
	if fake.isLegacyStore {
		return savedImages[0].RepoTags[0], "sha256:" + strings.TrimPrefix(savedImages[0].Config, "blobs/sha256/"), nil
	}
	return index.Manifests[0].Annotations["io.containerd.image.name"], index.Manifests[0].Digest.String(), nil
}

func openStore(t *testing.T, fakeDocker *imageDocker) *dockerimage.Store {
	t.Helper()
	server := httptest.NewServer(fakeDocker)
	t.Cleanup(server.Close)
	dockerAPI, err := client.New(client.WithHost("tcp://" + server.Listener.Addr().String()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dockerAPI.Close() })
	return dockerimage.NewStore(docker.New(dockerAPI))
}

func TestLoadImage(t *testing.T) {
	tests := []struct {
		name          string
		isLegacyStore bool
		// getLoadedName returns what the store calls an image that was loaded.
		getLoadedName func(image target.Image) string
	}{
		{
			name:          "in containerd's store",
			isLegacyStore: false,
			getLoadedName: func(image target.Image) string { return image.Name },
		},
		{
			name:          "in the older store",
			isLegacyStore: true,
			getLoadedName: func(image target.Image) string { return image.Config.Digest },
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fakeDocker := &imageDocker{isLegacyStore: tc.isLegacyStore, tags: map[string]string{}}
			store := openStore(t, fakeDocker)
			image := orchestratortest.NewImage(t, "registry.invalid/shop/api", "linux/arm64")
			_, digest, _ := strings.Cut(image.Name, "@")
			sameImage := image
			sameImage.Name = "server@" + digest

			sentBytes := int64(0)
			err := store.LoadImage(t.Context(), image, func(bytes int64) { sentBytes = bytes })
			if err != nil {
				t.Fatal(err)
			}
			if sentBytes < image.Layers[0].Size {
				t.Errorf("expected at least %d sent bytes, got %d", image.Layers[0].Size, sentBytes)
			}
			if err := store.LoadImage(t.Context(), sameImage, func(int64) {}); err != nil {
				t.Fatal(err)
			}
			if fakeDocker.loadCount != 1 {
				t.Errorf("expected the content to be loaded once, got %d", fakeDocker.loadCount)
			}

			imageNames := []string{image.Name, sameImage.Name, "nginx@" + image.Config.Digest}
			loadedImages, err := store.FindImages(t.Context(), imageNames)
			if err != nil {
				t.Fatal(err)
			}
			expectedImages := map[string]string{
				image.Name:     tc.getLoadedName(image),
				sameImage.Name: tc.getLoadedName(sameImage),
			}
			if !maps.Equal(loadedImages, expectedImages) {
				t.Errorf("expected the images %v, got %v", expectedImages, loadedImages)
			}

			for range 2 { // the second time, it is not there
				if err := store.RemoveImage(t.Context(), image.Name); err != nil {
					t.Fatal(err)
				}
			}
			loadedImages, err = store.FindImages(t.Context(), imageNames)
			if err != nil {
				t.Fatal(err)
			}
			delete(expectedImages, image.Name)
			if !maps.Equal(loadedImages, expectedImages) {
				t.Errorf("expected the images %v without the first name, got %v", expectedImages, loadedImages)
			}
		})
	}
}

// nemo down --rmi all removes many images at the same time.
func TestRemoveImageDuringAnotherRemoval(t *testing.T) {
	for _, repository := range []string{"registry.invalid/shop/api", "server", "[::1]:5000/shop/api"} {
		t.Run(repository, func(t *testing.T) {
			fakeDocker := &imageDocker{tags: map[string]string{}}
			store := openStore(t, fakeDocker)
			image := orchestratortest.NewImage(t, repository, "linux/arm64")
			if err := store.LoadImage(t.Context(), image, func(int64) {}); err != nil {
				t.Fatal(err)
			}
			fakeDocker.isRemovingAnotherImage = true
			if err := store.RemoveImage(t.Context(), image.Name); err != nil {
				t.Fatal(err)
			}
			if len(fakeDocker.tags) > 0 {
				t.Errorf("expected no image, got %v", fakeDocker.tags)
			}
		})
	}
}

// Docker reads the content of all the images that it lists: a list of all of them is slow,
// and fails if another command removes one at the same time.
func TestLoadImageDuringAnotherRemoval(t *testing.T) {
	for _, isLegacyStore := range []bool{false, true} {
		for _, repository := range []string{"registry.invalid/shop/api", "server", "[::1]:5000/shop/api"} {
			t.Run(fmt.Sprintf("%s, older store: %t", repository, isLegacyStore), func(t *testing.T) {
				fakeDocker := &imageDocker{
					isLegacyStore:          isLegacyStore,
					tags:                   map[string]string{},
					isRemovingAnotherImage: true,
				}
				store := openStore(t, fakeDocker)
				image := orchestratortest.NewImage(t, repository, "linux/arm64")
				_, digest, _ := strings.Cut(image.Name, "@")
				sameImage := image
				sameImage.Name = "worker@" + digest

				for _, loadedImage := range []target.Image{image, sameImage} {
					if err := store.LoadImage(t.Context(), loadedImage, func(int64) {}); err != nil {
						t.Fatal(err)
					}
				}
				if fakeDocker.loadCount != 1 {
					t.Errorf("expected the content to be loaded once, got %d", fakeDocker.loadCount)
				}
				loadedImages, err := store.FindImages(t.Context(), []string{image.Name, sameImage.Name})
				if err != nil {
					t.Fatal(err)
				}
				if len(loadedImages) != 2 {
					t.Errorf("expected both names to be found, got %v", loadedImages)
				}
			})
		}
	}
}

// Another image takes the tag that nemo gave.
func TestFindImagesAfterATagMoved(t *testing.T) {
	fakeDocker := &imageDocker{isLegacyStore: true, tags: map[string]string{}}
	store := openStore(t, fakeDocker)
	image := orchestratortest.NewImage(t, "registry.invalid/shop/api", "linux/arm64")
	if err := store.LoadImage(t.Context(), image, func(int64) {}); err != nil {
		t.Fatal(err)
	}
	for tag := range fakeDocker.tags {
		fakeDocker.tags[tag] = "sha256:another"
	}
	loadedImages, err := store.FindImages(t.Context(), []string{image.Name})
	if err != nil {
		t.Fatal(err)
	}
	if len(loadedImages) > 0 {
		t.Errorf("expected no image, got %v", loadedImages)
	}
}

// interruptedDocker is a Docker where only the container of an ended Swarm task has
// the image. The person interrupts nemo while it waits for Swarm to remove this
// container.
type interruptedDocker struct {
	client.APIClient
	interrupt context.CancelFunc
	// listError is what the list of the containers returns.
	listError error
}

func (docker interruptedDocker) ImageRemove(context.Context, string, client.ImageRemoveOptions) (client.ImageRemoveResult, error) {
	return client.ImageRemoveResult{}, errdefs.Errorf(errdefs.ErrConflict, "image is being used by stopped container c1")
}

func (docker interruptedDocker) ContainerList(context.Context, client.ContainerListOptions) (client.ContainerListResult, error) {
	docker.interrupt()
	endedTask := container.Summary{
		ID:     "c1",
		State:  container.StateExited,
		Labels: map[string]string{"com.docker.swarm.task.id": "t1"},
	}
	return client.ContainerListResult{Items: []container.Summary{endedTask}}, docker.listError
}

func TestRemoveImageInterrupted(t *testing.T) {
	for name, listError := range map[string]error{
		"while it waits": nil,
		"while it lists": context.Canceled,
	} {
		t.Run(name, func(t *testing.T) {
			ctx, interrupt := context.WithCancel(t.Context())
			defer interrupt()
			dockerAPI := interruptedDocker{interrupt: interrupt, listError: listError}

			err := dockerimage.NewStore(docker.New(dockerAPI)).RemoveImage(ctx, "shop/api:1")

			if !errors.Is(err, context.Canceled) || errdefs.IsConflict(err) {
				t.Errorf("expected context.Canceled and no conflict, got %v", err)
			}
		})
	}
}

// Docker refuses to remove the image, then fails to list its containers.
func TestRemoveImageListError(t *testing.T) {
	dockerAPI := interruptedDocker{interrupt: func() {}, listError: errors.New("connection lost")}
	err := dockerimage.NewStore(docker.New(dockerAPI)).RemoveImage(t.Context(), "shop/api:1")
	if !errdefs.IsConflict(err) {
		t.Errorf("expected errdefs.ErrConflict, got %v", err)
	}
}

func TestRemoveImageInUse(t *testing.T) {
	fakeDocker := &imageDocker{
		tags:       map[string]string{},
		containers: []container.Summary{{ID: "c1", State: container.StateRunning}},
	}
	err := openStore(t, fakeDocker).RemoveImage(t.Context(), "shop/api:1")
	if !errors.Is(err, errdefs.ErrConflict) {
		t.Errorf("expected errdefs.ErrConflict, got %v", err)
	}
}

// newManifestSummary returns what containerd's store says of one platform of an
// image. The platform is empty if neither the index nor a config says it.
func newManifestSummary(manifestDigest, architecture string, isAvailable bool) image.ManifestSummary {
	platform := ocispec.Platform{}
	if architecture != "" {
		platform = ocispec.Platform{OS: "linux", Architecture: architecture}
	}
	return image.ManifestSummary{
		ID:        manifestDigest,
		Kind:      image.ManifestKindImage,
		Available: isAvailable,
		ImageData: &image.ImageProperties{Platform: platform},
	}
}

// The Docker runs linux/arm64.
func TestFindImagesOfOtherPlatform(t *testing.T) {
	const indexDigest = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
	const imageName = "nginx@" + indexDigest
	tests := []struct {
		name      string
		manifests []image.ManifestSummary
		isFound   bool
	}{
		{
			name: "the content for this machine",
			manifests: []image.ManifestSummary{
				newManifestSummary("sha256:a", "amd64", false),
				newManifestSummary("sha256:b", "arm64", true),
			},
			isFound: true,
		},
		{
			name: "the content for another platform only",
			manifests: []image.ManifestSummary{
				newManifestSummary("sha256:a", "amd64", true),
				newManifestSummary("sha256:b", "arm64", false),
			},
			isFound: false,
		},
		{
			name: "the content for an older variant only",
			manifests: []image.ManifestSummary{
				newManifestSummary("sha256:a", "arm", true),
				newManifestSummary("sha256:b", "arm64", false),
			},
			isFound: false,
		},
		{
			name:      "an image that has no content for this machine",
			manifests: []image.ManifestSummary{newManifestSummary("sha256:a", "amd64", true)},
			isFound:   true,
		},
		{
			name: "an index that does not list its platforms",
			manifests: []image.ManifestSummary{
				newManifestSummary("sha256:a", "", false),
				newManifestSummary("sha256:b", "arm64", true),
			},
			isFound: true,
		},
		{
			name:    "the older store, which lists no manifest",
			isFound: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fakeDocker := &imageDocker{
				pulledNames: map[string]string{imageName: indexDigest},
				manifests:   map[string][]image.ManifestSummary{indexDigest: tc.manifests},
			}
			loadedImages, err := openStore(t, fakeDocker).FindImages(t.Context(), []string{imageName})
			if err != nil {
				t.Fatal(err)
			}
			_, isFound := loadedImages[imageName]
			if isFound != tc.isFound {
				t.Errorf("expected the image to be found: %t, got %v", tc.isFound, loadedImages)
			}
		})
	}
}

// Somebody pulled the image for another platform: nemo loads it for this machine.
func TestLoadImageOfOtherPlatform(t *testing.T) {
	loadedImage := orchestratortest.NewImage(t, "registry.invalid/shop/api", "linux/arm64")
	imageID := loadedImage.Manifests[0].Digest
	fakeDocker := &imageDocker{
		tags:        map[string]string{},
		pulledNames: map[string]string{loadedImage.Name: imageID},
		manifests: map[string][]image.ManifestSummary{
			imageID: {
				newManifestSummary("sha256:a", "s390x", true),
				newManifestSummary(loadedImage.Manifests[1].Digest, "arm64", false),
			},
		},
	}
	store := openStore(t, fakeDocker)

	if err := store.LoadImage(t.Context(), loadedImage, func(int64) {}); err != nil {
		t.Fatal(err)
	}
	if fakeDocker.loadCount != 1 {
		t.Errorf("expected the content to be loaded once, got %d", fakeDocker.loadCount)
	}
	loadedImages, err := store.FindImages(t.Context(), []string{loadedImage.Name})
	if err != nil {
		t.Fatal(err)
	}
	if loadedImages[loadedImage.Name] != loadedImage.Name {
		t.Errorf("expected image %s to be found after its load, got %v", loadedImage.Name, loadedImages)
	}
}

func TestFindImagesErrors(t *testing.T) {
	tests := []struct {
		name          string
		imageName     string
		expectedError string
	}{
		{
			name:          "a name that Docker does not accept",
			imageName:     "shop/API@sha256:1",
			expectedError: `image "shop/API@sha256:1" is not a valid image name: `,
		},
		{
			name:          "a name without a digest",
			imageName:     "nginx:1",
			expectedError: "image nginx:1 has no digest",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := openStore(t, &imageDocker{}).FindImages(t.Context(), []string{tc.imageName})
			if !errors.Is(err, errdefs.ErrInvalid) {
				t.Errorf("expected errdefs.ErrInvalid, got %v", err)
			}
			if err == nil || !strings.HasPrefix(err.Error(), tc.expectedError) {
				t.Errorf("expected the error %q, got %v", tc.expectedError, err)
			}
		})
	}
}
