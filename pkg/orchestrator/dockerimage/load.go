package dockerimage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"sync"

	"github.com/moby/moby/client"
	"github.com/moby/moby/client/pkg/jsonmessage"
	"github.com/opencontainers/go-digest"

	"github.com/sntns/nemo/pkg/docker"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/target"
)

// LoadImage loads an image as docker load does. If Docker already has the same
// content under another name, it only adds a tag, as docker tag does. It calls
// reportSentBytes with the number of bytes sent so far, as it sends them.
func (store *Store) LoadImage(ctx context.Context, image target.Image, reportSentBytes func(sentBytes int64)) error {
	taggedNamePrefix, err := buildTaggedNamePrefix(image.Name)
	if err != nil {
		return err
	}
	taggedName := taggedNamePrefix + digest.Digest(image.Config.Digest).Encoded()

	// Two names of the same content may be loaded at the same time. The second
	// one waits, and then finds the content in Docker.
	storedLock, _ := store.contentLocks.LoadOrStore(image.Config.Digest, &sync.Mutex{})
	contentLock := storedLock.(*sync.Mutex)
	contentLock.Lock()
	defer contentLock.Unlock()

	existingID, err := store.findImageContent(ctx, image)
	if err != nil {
		return err
	}
	if existingID != "" {
		_, err := store.dockerClient.API().ImageTag(ctx, client.ImageTagOptions{Source: existingID, Target: taggedName})
		if err != nil {
			return fmt.Errorf("tagging the image: %w", err)
		}
	} else {
		archiveReader, archiveWriter := io.Pipe()
		archiveError := make(chan error, 1)
		go func() {
			err := writeArchive(&progressWriter{writer: archiveWriter, reportSentBytes: reportSentBytes}, image, taggedName)
			archiveWriter.CloseWithError(err)
			archiveError <- err
		}()
		messages, loadError := store.dockerClient.API().ImageLoad(ctx, archiveReader, client.ImageLoadWithQuiet(true))
		// Docker reports a load that fails in its messages.
		var messageError error
		if loadError == nil {
			messageError = errors.Join(
				jsonmessage.DisplayJSONMessagesStream(messages, io.Discard, 0, false, nil),
				messages.Close(),
			)
		}
		archiveReader.CloseWithError(io.ErrClosedPipe)
		// ErrClosedPipe means that Docker stopped reading: loadError or messageError
		// says why.
		err := <-archiveError
		if err != nil && !errors.Is(err, io.ErrClosedPipe) {
			return fmt.Errorf("reading the image: %w", err)
		}
		if loadError != nil {
			return fmt.Errorf("loading the image: %w", loadError)
		}
		if messageError != nil {
			return fmt.Errorf("loading the image: %w", messageError)
		}
	}

	loadedID, err := store.findImageContent(ctx, image)
	if err != nil {
		return err
	}
	if loadedID == "" {
		return errdefs.Errorf(errdefs.ErrIntegrity, "Docker loaded image %s, but the loaded image does not have the expected digest", image.Name)
	}
	return nil
}

// findImageContent returns the ID of the image of this Docker that has the same
// content, for the same platform, under any name. It returns an empty string if
// there is none.
func (store *Store) findImageContent(ctx context.Context, image target.Image) (string, error) {
	// The ID of an image is the digest of its manifest in the containerd store, and the
	// digest of its config in the older one.
	imageIDs := []string{image.Manifests[0].Digest, image.Config.Digest}
	isFound := false
	filters := client.Filters{}
	for _, imageID := range imageIDs {
		inspectResult, err := store.dockerClient.API().ImageInspect(ctx, imageID)
		if docker.IsNotFound(err) {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("inspecting image %s: %w", imageID, err)
		}
		isFound = true
		for _, foundName := range slices.Concat(inspectResult.RepoTags, inspectResult.RepoDigests) {
			repositoryPattern, err := buildRepositoryPattern(foundName)
			if err != nil {
				return "", err
			}
			filters.Add("reference", repositoryPattern)
		}
	}
	if !isFound {
		return "", nil
	}

	foundImages, err := store.dockerClient.API().ImageList(ctx, client.ImageListOptions{
		Manifests: true,
		Filters:   filters,
	})
	if err != nil {
		return "", fmt.Errorf("listing images: %w", err)
	}
	platformManifest := image.Manifests[len(image.Manifests)-1]
	for _, foundImage := range foundImages.Items {
		if !slices.Contains(imageIDs, foundImage.ID) {
			continue
		}
		// The containerd store may have the image for another platform only.
		hasPlatform := true
		for _, manifest := range foundImage.Manifests {
			if manifest.ID == platformManifest.Digest && !manifest.Available {
				hasPlatform = false
			}
		}
		if hasPlatform {
			return foundImage.ID, nil
		}
	}
	return "", nil
}

// progressWriter reports how many bytes were written through it.
type progressWriter struct {
	writer          io.Writer
	reportSentBytes func(sentBytes int64)
	sentBytes       int64
}

func (progress *progressWriter) Write(data []byte) (int, error) {
	writtenBytes, err := progress.writer.Write(data)
	progress.sentBytes += int64(writtenBytes)
	progress.reportSentBytes(progress.sentBytes)
	return writtenBytes, err
}
