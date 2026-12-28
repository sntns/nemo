package orchestratortest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/types"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/target"
)

// testImages checks an orchestrator.ImageLoader. If it is also an
// orchestrator.ImageRemover, testImages checks that it removes the loaded images.
func testImages(t *testing.T, newHarness func(t *testing.T) Harness) {
	t.Run("load, find and remove", func(t *testing.T) {
		imageLoader, platform := openImageLoader(t, newHarness)
		image := NewImage(t, "registry.invalid/shop/api", platform)
		otherImage := NewImage(t, "server", platform)
		imageNames := []string{image.Name, otherImage.Name}
		checkLoadedImages(t, imageLoader, imageNames, nil)

		sentBytes := int64(0)
		err := imageLoader.LoadImage(t.Context(), image, func(bytes int64) { sentBytes = bytes })
		if err != nil {
			t.Fatal(err)
		}
		checkLoadedImages(t, imageLoader, imageNames, []target.Image{image})
		if sentBytes < image.Layers[0].Size {
			t.Errorf("expected the progress to reach the %d bytes of the layer, got %d", image.Layers[0].Size, sentBytes)
		}
		if err := imageLoader.LoadImage(t.Context(), image, ignoreSentBytes); err != nil {
			t.Errorf("expected a second load to succeed, got %v", err)
		}

		imageRemover, ok := imageLoader.(orchestrator.ImageRemover)
		if !ok {
			return
		}
		if err := imageRemover.RemoveImage(t.Context(), image.Name); err != nil {
			t.Errorf("expected its removal to succeed, got %v", err)
		}
		if err := imageRemover.RemoveImage(t.Context(), image.Name); err != nil {
			t.Errorf("expected a second removal to succeed, got %v", err)
		}
		checkLoadedImages(t, imageLoader, imageNames, nil)
	})

	t.Run("an index without a platform", func(t *testing.T) {
		imageLoader, platform := openImageLoader(t, newHarness)
		image := openImage(t, "registry.invalid/shop/api", platform, newImageIndex(t, platform, false))
		if err := imageLoader.LoadImage(t.Context(), image, ignoreSentBytes); err != nil {
			t.Fatal(err)
		}
		checkLoadedImages(t, imageLoader, []string{image.Name}, []target.Image{image})
		removeImages(t, imageLoader, []string{image.Name})
	})

	t.Run("an index in another index", func(t *testing.T) {
		imageLoader, platform := openImageLoader(t, newHarness)
		innerIndex := newImageIndex(t, platform, false)
		outerIndex := mutate.AppendManifests(
			mutate.IndexMediaType(empty.Index, types.OCIImageIndex),
			mutate.IndexAddendum{Add: innerIndex},
		)
		image := openImage(t, "registry.invalid/shop/api", platform, outerIndex)
		if err := imageLoader.LoadImage(t.Context(), image, ignoreSentBytes); err != nil {
			t.Fatal(err)
		}
		checkLoadedImages(t, imageLoader, []string{image.Name}, []target.Image{image})
		removeImages(t, imageLoader, []string{image.Name})
	})

	t.Run("the content of several names is sent once", func(t *testing.T) {
		imageLoader, platform := openImageLoader(t, newHarness)
		image := NewImage(t, "registry.invalid/shop/mongo-control", platform)
		_, digest, _ := strings.Cut(image.Name, "@")
		imageNames := []string{
			image.Name,
			"registry.invalid/shop/mongo-data@" + digest,
			"mongo@" + digest,
		}
		openCount := atomic.Int32{}
		openLayer := image.Layers[0].Open
		image.Layers = slices.Clone(image.Layers)
		image.Layers[0].Open = func() (io.ReadCloser, error) {
			openCount.Add(1)
			return openLayer()
		}

		loads := sync.WaitGroup{}
		images := make([]target.Image, len(imageNames))
		for i, imageName := range imageNames {
			images[i] = image
			images[i].Name = imageName
			loads.Go(func() {
				if err := imageLoader.LoadImage(t.Context(), images[i], ignoreSentBytes); err != nil {
					t.Errorf("%s: %v", imageName, err)
				}
			})
		}
		loads.Wait()

		if openCount.Load() != 1 {
			t.Errorf("expected the layer to be read once, got %d times", openCount.Load())
		}
		checkLoadedImages(t, imageLoader, imageNames, images)
		removeImages(t, imageLoader, imageNames)
	})

	t.Run("an image that the target only has for another platform", func(t *testing.T) {
		imageLoader, platform := openImageLoader(t, newHarness)
		index := newImageIndex(t, platform, true)
		otherImage := openImage(t, "registry.invalid/shop/other", otherPlatform, index)
		if err := imageLoader.LoadImage(t.Context(), otherImage, ignoreSentBytes); err != nil {
			t.Fatal(err)
		}
		foundImages, err := imageLoader.FindImages(t.Context(), []string{otherImage.Name})
		if err != nil {
			t.Fatal(err)
		}
		// The older store of Docker names the image by an ID. It cannot tell for
		// which platform it has the image.
		if foundImages[otherImage.Name] == otherImage.Name {
			t.Error("expected the image not to be found, because the target only has it for another platform")
		}

		image := openImage(t, "registry.invalid/shop/api", platform, index)
		sentBytes := int64(0)
		err = imageLoader.LoadImage(t.Context(), image, func(bytes int64) { sentBytes = bytes })
		if err != nil {
			t.Error(err)
		}
		if sentBytes == 0 {
			t.Error("expected the content of this platform to be sent")
		}
		checkLoadedImages(t, imageLoader, []string{image.Name}, []target.Image{image})
		removeImages(t, imageLoader, []string{otherImage.Name, image.Name})
	})

	t.Run("several images that share a layer, at the same time", func(t *testing.T) {
		imageLoader, platform := openImageLoader(t, newHarness)
		var images []target.Image
		var imageNames []string
		for i := range 6 {
			image := NewImage(t, fmt.Sprintf("registry.invalid/shop/service-%d", i), platform)
			images = append(images, image)
			imageNames = append(imageNames, image.Name)
		}
		loads := sync.WaitGroup{}
		for _, image := range images {
			loads.Go(func() {
				if err := imageLoader.LoadImage(t.Context(), image, ignoreSentBytes); err != nil {
					t.Errorf("%s: %v", image.Name, err)
				}
			})
		}
		loads.Wait()
		checkLoadedImages(t, imageLoader, imageNames, images)
		removeImages(t, imageLoader, imageNames)
	})

	t.Run("the names of a content are loaded and removed one by one", func(t *testing.T) {
		imageLoader, platform := openImageLoader(t, newHarness)
		image := NewImage(t, "registry.invalid/shop/api", platform)
		_, digest, _ := strings.Cut(image.Name, "@")
		imageNames := []string{
			image.Name,
			"registry.invalid/blog/api@" + digest,
			"gill@" + digest,
		}
		images := make([]target.Image, len(imageNames))
		for i, imageName := range imageNames {
			images[i] = image
			images[i].Name = imageName
			if err := imageLoader.LoadImage(t.Context(), images[i], ignoreSentBytes); err != nil {
				t.Fatal(err)
			}
			checkLoadedImages(t, imageLoader, imageNames, images[:i+1])
		}

		imageRemover, ok := imageLoader.(orchestrator.ImageRemover)
		if !ok {
			return
		}
		for i, imageName := range imageNames {
			if err := imageRemover.RemoveImage(t.Context(), imageName); err != nil {
				t.Errorf("expected the removal of %s to succeed, got %v", imageName, err)
			}
			checkLoadedImages(t, imageLoader, imageNames, images[i+1:])
		}
	})

	t.Run("a damaged image is not loaded", func(t *testing.T) {
		imageLoader, platform := openImageLoader(t, newHarness)
		image := NewImage(t, "registry.invalid/shop/api", platform)
		openLayer := image.Layers[0].Open
		image.Layers = slices.Clone(image.Layers)
		image.Layers[0].Open = func() (io.ReadCloser, error) {
			content, err := openLayer()
			return layerContent{io.MultiReader(io.LimitReader(content, 1000), damagedReader{}), content}, err
		}

		err := imageLoader.LoadImage(t.Context(), image, ignoreSentBytes)
		if !errors.Is(err, errdefs.ErrIntegrity) {
			t.Errorf("expected ErrIntegrity, got %v", err)
		}
		checkLoadedImages(t, imageLoader, []string{image.Name}, nil)
	})

	t.Run("an image whose load is canceled is not loaded", func(t *testing.T) {
		imageLoader, platform := openImageLoader(t, newHarness)
		image := NewImage(t, "registry.invalid/shop/api", platform)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		openLayer := image.Layers[0].Open
		image.Layers = slices.Clone(image.Layers)
		image.Layers[0].Open = func() (io.ReadCloser, error) {
			content, err := openLayer()
			return layerContent{io.MultiReader(io.LimitReader(content, 1000), cancelingReader{cancel}, content), content}, err
		}

		err := imageLoader.LoadImage(ctx, image, ignoreSentBytes)
		if !errors.Is(err, context.Canceled) {
			t.Errorf("expected context.Canceled, got %v", err)
		}
		checkLoadedImages(t, imageLoader, []string{image.Name}, nil)
	})
}

func ignoreSentBytes(int64) {}

// openImageLoader opens a new target, and returns the platform that it runs.
func openImageLoader(t *testing.T, newHarness func(t *testing.T) Harness) (imageLoader orchestrator.ImageLoader, platform string) {
	t.Helper()
	harness := newHarness(t)
	open := harness.Open
	if harness.OpenOnOneMachine != nil {
		open = harness.OpenOnOneMachine
	}
	imageLoader = open("shop").(orchestrator.ImageLoader)
	machine, err := imageLoader.GetMachine(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(machine.Platform, "/") {
		t.Fatalf("expected a platform such as linux/amd64, got %q", machine.Platform)
	}
	if machine.OtherMachineCount != 0 {
		t.Fatalf("expected a target of one machine, got %d other machines", machine.OtherMachineCount)
	}
	return imageLoader, machine.Platform
}

// checkLoadedImages checks which of these images the target has. The target
// must name each of them by a digest, so that the name cannot move to another
// content.
func checkLoadedImages(t *testing.T, imageLoader orchestrator.ImageLoader, imageNames []string, expectedImages []target.Image) {
	t.Helper()
	loadedImages, err := imageLoader.FindImages(t.Context(), imageNames)
	if err != nil {
		t.Fatal(err)
	}
	if len(loadedImages) != len(expectedImages) {
		t.Errorf("expected %d loaded images, got %d: %v", len(expectedImages), len(loadedImages), loadedImages)
	}
	for _, image := range expectedImages {
		loadedName := loadedImages[image.Name]
		if loadedName != image.Name && loadedName != image.Config.Digest {
			t.Errorf("expected image %s under a name that has its digest, got %q", image.Name, loadedName)
		}
	}
}

// removeImages removes the images of a test, if the target can remove images.
func removeImages(t *testing.T, imageLoader orchestrator.ImageLoader, imageNames []string) {
	t.Helper()
	imageRemover, ok := imageLoader.(orchestrator.ImageRemover)
	if !ok {
		return
	}
	for _, imageName := range imageNames {
		_ = imageRemover.RemoveImage(t.Context(), imageName)
	}
}

// damagedReader is a file that cannot be read, because it is damaged.
type damagedReader struct{}

func (damagedReader) Read([]byte) (int, error) {
	return 0, errdefs.Errorf(errdefs.ErrIntegrity, "the layer is damaged")
}

// layerContent reads something else than the file of a layer, and closes this file.
type layerContent struct {
	io.Reader
	io.Closer
}

// cancelingReader is an empty file that cancels a context when it is read.
type cancelingReader struct {
	cancel context.CancelFunc
}

func (reader cancelingReader) Read([]byte) (int, error) {
	reader.cancel()
	return 0, io.EOF
}
