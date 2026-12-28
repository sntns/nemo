package orchestratortest

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/containerd/platforms"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/target"
)

type fakeImage struct {
	// runName is the name by which the target runs the image.
	runName string
	// platformManifest is the digest of the manifest of the platform that was
	// loaded. It is empty for an image that was pulled.
	platformManifest string
	// isOfOtherPlatform is true if the target has the content of the image for
	// another platform only.
	isOfOtherPlatform bool
}

// SetMachine sets what GetMachine returns.
func (fake *FakeTarget) SetMachine(machine target.Machine) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.machine = machine
}

// UseLegacyImageStore makes the target act as a Docker with the older image
// store, which does not know a loaded image by its digest.
func (fake *FakeTarget) UseLegacyImageStore() {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.isLegacyImageStore = true
}

// AddPulledImages adds images, as if the target had pulled them from a registry.
func (fake *FakeTarget) AddPulledImages(imageNames ...string) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	for _, imageName := range imageNames {
		fake.images[imageName] = fakeImage{runName: imageName}
	}
}

// RemoveImagesContaining removes the images whose name contains one of these
// texts, as if the user had removed them by hand.
func (fake *FakeTarget) RemoveImagesContaining(texts ...string) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	maps.DeleteFunc(fake.images, func(imageName string, _ fakeImage) bool {
		return slices.ContainsFunc(texts, func(text string) bool { return strings.Contains(imageName, text) })
	})
}

// AttachToImage sets what uses an image. It replaces the former attachments.
func (fake *FakeTarget) AttachToImage(imageName string, attachments ...target.Attachment) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.imageAttachments[imageName] = attachments
}

// GetMachine implements orchestrator.ImageLoader.
func (fake *FakeTarget) GetMachine(context.Context) (target.Machine, error) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	return fake.machine, nil
}

// FindImages implements orchestrator.ImageLoader.
func (fake *FakeTarget) FindImages(_ context.Context, imageNames []string) (map[string]string, error) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	runNames := map[string]string{}
	for _, imageName := range imageNames {
		foundImage, exists := fake.images[imageName]
		if exists && !foundImage.isOfOtherPlatform {
			runNames[imageName] = foundImage.runName
		}
	}
	return runNames, nil
}

// LoadImage implements orchestrator.ImageLoader. It reads the whole image,
// except if its content is already there under another name.
func (fake *FakeTarget) LoadImage(ctx context.Context, image target.Image, reportSentBytes func(sentBytes int64)) error {
	fake.loadMutex.Lock()
	defer fake.loadMutex.Unlock()
	platformManifest := image.Manifests[len(image.Manifests)-1].Digest
	if !fake.hasImageContent(image.Name, platformManifest) {
		sentBytes := int64(0)
		for _, blob := range image.Blobs() {
			content, err := blob.Open()
			if err != nil {
				return err
			}
			blobSize, err := io.Copy(io.Discard, content)
			content.Close()
			if err != nil {
				return err
			}
			sentBytes += blobSize
			reportSentBytes(sentBytes)
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	// The target runs an image that has one platform only, whatever this one is.
	imagePlatform := ""
	if len(image.Manifests) > 1 {
		configFile, err := image.Config.Open()
		if err != nil {
			return err
		}
		defer configFile.Close()
		var config ocispec.Image
		if err := json.NewDecoder(configFile).Decode(&config); err != nil {
			return fmt.Errorf("reading the config of image %s: %w", image.Name, err)
		}
		imagePlatform = platforms.Format(config.Platform)
	}

	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	runName := image.Name
	if fake.isLegacyImageStore {
		runName = image.Config.Digest
	}
	fake.images[image.Name] = fakeImage{
		runName:           runName,
		platformManifest:  platformManifest,
		isOfOtherPlatform: imagePlatform != "" && imagePlatform != fake.machine.Platform,
	}
	fake.calls = append(fake.calls, "load image/"+image.Name)
	return nil
}

// hasImageContent reports whether the target has the content of an image for a
// platform, under any name.
func (fake *FakeTarget) hasImageContent(imageName, platformManifest string) bool {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	_, digest, _ := strings.Cut(imageName, "@")
	for foundName, foundImage := range fake.images {
		if !strings.HasSuffix(foundName, "@"+digest) {
			continue
		}
		if foundImage.platformManifest == "" || foundImage.platformManifest == platformManifest {
			return true
		}
	}
	return false
}

// RemoveImage implements orchestrator.ImageRemover. It refuses an image that
// AttachToImage says is in use.
func (fake *FakeTarget) RemoveImage(_ context.Context, imageName string) error {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	if len(fake.imageAttachments[imageName]) > 0 {
		return fmt.Errorf("image %s is in use: %w", imageName, errdefs.ErrConflict)
	}
	delete(fake.images, imageName)
	fake.calls = append(fake.calls, "remove image/"+imageName)
	return nil
}
