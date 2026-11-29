package bundle

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sync"

	"github.com/cnabio/cnab-to-oci/relocation"
	"github.com/cnabio/cnab-to-oci/remotes"
	containerdremotes "github.com/containerd/containerd/v2/core/remotes"
	"github.com/containerd/errdefs"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"golang.org/x/sync/errgroup"
	"golang.org/x/sync/singleflight"

	"github.com/sntns/nemo/pkg/cnab"
	"github.com/sntns/nemo/pkg/transfer"
)

// concurrentCopies is how many images Push copies at once, as many as Docker's
// daemon pushes layers.
const concurrentCopies = 5

// Push writes the bundle and its images to destination, the way cnab-to-oci
// puts a bundle in a registry, which Porter reads: each image copied into
// the bundle's repository by its digest, then the bundle, as an index of
// them tagged with the bundle's version unless destination names a tag.
// sources are the images of the bundle, the invocation image's included,
// read where they are.
func Push(ctx context.Context, built cnab.ExtendedBundle, sources []transfer.Image, destination Location) (ocispec.Descriptor, error) {
	target, err := destination.named(built.Version)
	if err != nil {
		return ocispec.Descriptor{}, err
	}
	resolver := destination.resolver()
	repository := target.WithoutVersion()

	byName := map[string]transfer.Image{}
	for _, source := range sources {
		byName[source.Name] = source
	}
	images := baseImages(built)
	for _, image := range images {
		if _, ok := byName[image.Image]; !ok {
			return ocispec.Descriptor{}, fmt.Errorf("image %s has no location to copy it from", image.Image)
		}
	}
	copier := &graphCopier{destination: resolver, repository: repository}
	relocationMap := relocation.ImageRelocationMap{}
	var relocated sync.Mutex
	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(concurrentCopies)
	for _, image := range images {
		group.Go(func() error {
			fetcher, descriptor, err := byName[image.Image].Source(groupCtx)
			if err != nil {
				return fmt.Errorf("image %s: %w", image.Image, err)
			}
			if descriptor.Digest.String() != image.Digest {
				return fmt.Errorf("image %s is %s where it is read, the bundle was built with %s: build it again", image.Image, descriptor.Digest, image.Digest)
			}
			if err := copier.copy(groupCtx, fetcher, descriptor); err != nil {
				return fmt.Errorf("copying image %s to %s: %w", image.Image, destination, err)
			}
			reference, err := repository.WithDigest(descriptor.Digest)
			if err != nil {
				return err
			}
			relocated.Lock()
			relocationMap[image.Image] = reference.String()
			relocated.Unlock()
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return ocispec.Descriptor{}, err
	}

	descriptor, err := remotes.Push(ctx, &built.Bundle, relocationMap, target.Named, resolver, true)
	if err != nil {
		return ocispec.Descriptor{}, fmt.Errorf("pushing the bundle to %s: %w", destination, err)
	}
	return descriptor, nil
}

// Pull reads the bundle at the location. From a registry, its relocation
// map says where its images are; a layout's images are on no registry, so
// it has none.
func Pull(ctx context.Context, location Location) (cnab.BundleReference, error) {
	named, err := location.named("")
	if err != nil {
		return cnab.BundleReference{}, err
	}
	pulled, relocationMap, dgst, err := remotes.Pull(ctx, named.Named, location.resolver())
	if err != nil {
		return cnab.BundleReference{}, fmt.Errorf("pulling the bundle at %s: %w", location, err)
	}
	extended, err := cnab.NewBundle(*pulled)
	if err != nil {
		return cnab.BundleReference{}, fmt.Errorf("the bundle at %s: %w", location, err)
	}
	if location.Transport == Layout {
		relocationMap = nil
	}
	return cnab.BundleReference{Reference: named, Digest: dgst, Definition: extended, RelocationMap: relocationMap}, nil
}

// Copy copies the bundle at source and its images to destination, as
// porter copy does: from an OCI layout to a registry, for one. The bundle
// is tagged with its version unless destination names a tag.
func Copy(ctx context.Context, source, destination Location) (ocispec.Descriptor, error) {
	pulled, err := Pull(ctx, source)
	if err != nil {
		return ocispec.Descriptor{}, err
	}
	return Push(ctx, pulled.Definition, ImagesOf(pulled.Definition, pulled.RelocationMap, source.String()), destination)
}

// graphCopier copies images to a repository, each blob once however many of
// the images share it.
type graphCopier struct {
	destination containerdremotes.Resolver
	repository  cnab.OCIReference
	copies      singleflight.Group
}

// copy copies the manifest or the index, and what it references, to the
// repository, children first: a registry refuses a manifest whose blobs it
// does not have. So a manifest the destination has comes with all it
// references, and is skipped whole; a blob it has is not even read.
func (copier *graphCopier) copy(ctx context.Context, fetcher containerdremotes.Fetcher, descriptor ocispec.Descriptor) error {
	_, err, _ := copier.copies.Do(descriptor.Digest.String(), func() (any, error) {
		return nil, copier.copyOnce(ctx, fetcher, descriptor)
	})
	return err
}

func (copier *graphCopier) copyOnce(ctx context.Context, fetcher containerdremotes.Fetcher, descriptor ocispec.Descriptor) error {
	if !isManifest(descriptor.MediaType) {
		return push(ctx, copier.destination, copier.repository.Canonical(), descriptor, func() (io.ReadCloser, error) {
			return fetcher.Fetch(ctx, descriptor)
		})
	}
	// A manifest is pushed by its digest: under a tag, a registry would name it by the tag.
	byDigest, err := copier.repository.WithDigest(descriptor.Digest)
	if err != nil {
		return err
	}
	if _, _, err := copier.destination.Resolve(ctx, byDigest.Canonical()); err == nil {
		return nil
	} else if !errdefs.IsNotFound(err) {
		return err
	}

	reader, err := fetcher.Fetch(ctx, descriptor)
	if err != nil {
		return err
	}
	defer reader.Close()
	data, err := io.ReadAll(reader)
	if err != nil {
		return err
	}
	var manifest struct {
		Manifests []ocispec.Descriptor `json:"manifests"`
		Config    *ocispec.Descriptor  `json:"config"`
		Layers    []ocispec.Descriptor `json:"layers"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return fmt.Errorf("%s: %w", descriptor.Digest, err)
	}
	children := append(manifest.Manifests, manifest.Layers...)
	if manifest.Config != nil {
		children = append(children, *manifest.Config)
	}
	for _, child := range children {
		if err := copier.copy(ctx, fetcher, child); err != nil {
			return err
		}
	}
	return push(ctx, copier.destination, byDigest.Canonical(), descriptor, func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(data)), nil
	})
}

// push writes the content open reads, unless the destination has it.
func push(ctx context.Context, destination containerdremotes.Resolver, ref string, descriptor ocispec.Descriptor, open func() (io.ReadCloser, error)) error {
	pusher, err := destination.Pusher(ctx, ref)
	if err != nil {
		return err
	}
	writer, err := pusher.Push(ctx, descriptor)
	if errdefs.IsAlreadyExists(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer writer.Close()
	content, err := open()
	if err != nil {
		return err
	}
	defer content.Close()
	if _, err := io.Copy(writer, content); err != nil {
		return err
	}
	if err := writer.Commit(ctx, descriptor.Size, descriptor.Digest); err != nil && !errdefs.IsAlreadyExists(err) {
		return err
	}
	return nil
}
