package dockerimage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/moby/moby/client"
	"github.com/moby/moby/client/pkg/jsonmessage"
	"github.com/opencontainers/go-digest"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/target"
)

// LoadImage loads an image as docker load does. If Docker already has the same
// content under another name, it only adds a tag, as docker tag does. It calls
// reportSentBytes with the number of bytes sent so far, as it sends them.
func (store *Store) LoadImage(ctx context.Context, image target.Image, reportSentBytes func(sentBytes int64)) error {
	tagPrefix, err := buildLoadedTagPrefix(image.Name)
	if err != nil {
		return err
	}
	tag := tagPrefix + digest.Digest(image.Config.Digest).Encoded()

	// Two names of the same content may be loaded at the same time. The second
	// one waits, and then finds the content in Docker.
	storedLock, _ := store.contentLocks.LoadOrStore(image.Config.Digest, &sync.Mutex{})
	contentLock := storedLock.(*sync.Mutex)
	contentLock.Lock()
	defer contentLock.Unlock()

	// Look for the content under any name. The ID of an image is the digest of
	// its manifest in the containerd store, and the digest of its config in the
	// older one. The containerd store may have the image for another platform
	// only.
	existingID := ""
	foundImages, err := store.dockerClient.API().ImageList(ctx, client.ImageListOptions{Manifests: true})
	if err != nil {
		return fmt.Errorf("listing images: %w", err)
	}
	platformManifest := image.Manifests[len(image.Manifests)-1]
	for _, foundImage := range foundImages.Items {
		if foundImage.ID != image.Manifests[0].Digest && foundImage.ID != image.Config.Digest {
			continue
		}
		isPlatformMissing := false
		for _, manifest := range foundImage.Manifests {
			if manifest.ID == platformManifest.Digest && !manifest.Available {
				isPlatformMissing = true
			}
		}
		if !isPlatformMissing {
			existingID = foundImage.ID
			break
		}
	}

	if existingID != "" {
		_, err := store.dockerClient.API().ImageTag(ctx, client.ImageTagOptions{Source: existingID, Target: tag})
		if err != nil {
			return fmt.Errorf("tagging the image: %w", err)
		}
	} else {
		archiveReader, archiveWriter := io.Pipe()
		archiveError := make(chan error, 1)
		go func() {
			err := writeArchive(&progressWriter{writer: archiveWriter, reportSentBytes: reportSentBytes}, image, tag)
			archiveWriter.CloseWithError(err)
			archiveError <- err
		}()
		loadResult, loadError := store.dockerClient.API().ImageLoad(ctx, archiveReader, client.ImageLoadWithQuiet(true))
		if loadError == nil {
			loadError = errors.Join(
				jsonmessage.DisplayJSONMessagesStream(loadResult, io.Discard, 0, false, nil),
				loadResult.Close(),
			)
		}
		archiveReader.CloseWithError(io.ErrClosedPipe)
		// ErrClosedPipe means that Docker stopped reading: loadError says why.
		err := <-archiveError
		if err != nil && !errors.Is(err, io.ErrClosedPipe) {
			return fmt.Errorf("reading the image: %w", err)
		}
		if loadError != nil {
			return fmt.Errorf("loading the image: %w", loadError)
		}
	}

	loadedImages, err := store.FindLoadedImages(ctx, []string{image.Name})
	if err != nil {
		return err
	}
	if loadedImages[image.Name] == "" {
		return errdefs.Errorf(errdefs.ErrIntegrity, "the image that Docker loaded does not have the expected digest")
	}
	return nil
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
