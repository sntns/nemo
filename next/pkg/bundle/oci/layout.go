package oci

import (
	"context"
	"encoding/json"
	"io"
	"slices"
	"strings"

	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/layout"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/partial"
	"github.com/google/go-containerregistry/pkg/v1/types"
	"github.com/opencontainers/go-digest"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/sntns/nemo/next/pkg/errdefs"
)

// layoutFolder reads and writes the folder of an OCI layout. It checks each
// blob that it reads against its digest. go-containerregistry does so for a
// registry, but not for a layout.
type layoutFolder struct {
	// ctx is a field because the methods of go-containerregistry have no context.
	ctx  context.Context
	path layout.Path
}

func newLayoutFolder(ctx context.Context, path string) layoutFolder {
	return layoutFolder{ctx: ctx, path: layout.Path(path)}
}

// findManifest finds a manifest by its digest, or else by its tag. With
// neither, the layout must have only one manifest. A digest is found even if
// index.json does not list it any more.
func (f layoutFolder) findManifest(tag, digest string) (mutate.Appendable, error) {
	if digest != "" {
		manifestDigest, err := v1.NewHash(digest)
		if err != nil {
			return nil, errdefs.Errorf(errdefs.ErrInvalid, "%w", err)
		}
		return f.readManifest(manifestDigest)
	}

	descriptors, err := f.listManifests()
	if err != nil {
		return nil, err
	}
	// docker buildx may list the same image twice, with two tags.
	var foundDigests []v1.Hash
	for _, descriptor := range descriptors {
		if tag != "" && descriptor.Annotations[ocispec.AnnotationRefName] != tag {
			continue
		}
		if !slices.Contains(foundDigests, descriptor.Digest) {
			foundDigests = append(foundDigests, descriptor.Digest)
		}
	}
	if len(foundDigests) == 0 && tag != "" {
		return nil, errdefs.Errorf(errdefs.ErrNotFound, "tag %s not found in the OCI layout", tag)
	}
	if len(foundDigests) == 0 {
		return nil, errdefs.Errorf(errdefs.ErrNotFound, "the OCI layout is empty")
	}
	if len(foundDigests) > 1 {
		tags, err := f.listTags()
		if err != nil {
			return nil, err
		}
		return nil, errdefs.Errorf(errdefs.ErrInvalid, "the OCI layout contains %d manifests: choose one with oci:PATH:TAG (tags: %s)", len(foundDigests), strings.Join(tags, ", "))
	}
	return f.readManifest(foundDigests[0])
}

// listManifests returns the manifests that index.json lists.
func (f layoutFolder) listManifests() ([]v1.Descriptor, error) {
	index, err := f.path.ImageIndex()
	if err != nil {
		return nil, err
	}
	indexManifest, err := index.IndexManifest()
	if err != nil {
		return nil, err
	}
	return indexManifest.Manifests, nil
}

func (f layoutFolder) listTags() ([]string, error) {
	descriptors, err := f.listManifests()
	if err != nil {
		return nil, err
	}
	var tags []string
	for _, descriptor := range descriptors {
		tag := descriptor.Annotations[ocispec.AnnotationRefName]
		if tag != "" {
			tags = append(tags, tag)
		}
	}
	slices.Sort(tags)
	return slices.Compact(tags), nil
}

// readManifest reads an index or an image. The media type in the manifest tells
// which one. An OCI manifest may have no media type. It is an index if it has
// the field manifests.
func (f layoutFolder) readManifest(digest v1.Hash) (mutate.Appendable, error) {
	rawManifest, err := f.readBlob(digest)
	if err != nil {
		return nil, err
	}
	var header struct {
		MediaType types.MediaType   `json:"mediaType"`
		Manifests []json.RawMessage `json:"manifests"`
	}
	if err := json.Unmarshal(rawManifest, &header); err != nil {
		return nil, errdefs.Errorf(errdefs.ErrInvalid, "%s is not a valid manifest: %w", digest, err)
	}

	mediaType := header.MediaType
	if mediaType == "" && header.Manifests != nil {
		mediaType = types.OCIImageIndex
	} else if mediaType == "" {
		mediaType = types.OCIManifestSchema1
	}
	if mediaType.IsIndex() {
		return &layoutIndex{
			folder:      f,
			mediaType:   mediaType,
			rawManifest: rawManifest,
		}, nil
	}
	return partial.CompressedToImage(&layoutImage{
		folder:      f,
		mediaType:   mediaType,
		rawManifest: rawManifest,
	})
}

func (f layoutFolder) readBlob(blobDigest v1.Hash) ([]byte, error) {
	blob, err := f.openBlob(blobDigest)
	if err != nil {
		return nil, err
	}
	defer blob.Close()
	return io.ReadAll(blob)
}

func (f layoutFolder) openBlob(blobDigest v1.Hash) (io.ReadCloser, error) {
	file, err := f.path.Blob(blobDigest)
	if err != nil {
		return nil, err
	}
	return &verifiedBlob{
		ReadCloser: file,
		ctx:        f.ctx,
		name:       blobDigest.String() + " of oci:" + string(f.path),
		verifier:   digest.Digest(blobDigest.String()).Verifier(),
	}, nil
}

// verifiedBlob computes the digest of a blob while it is read. At the end, it
// returns an error if the digest is not the expected one.
type verifiedBlob struct {
	io.ReadCloser
	ctx      context.Context
	name     string
	verifier digest.Verifier
}

func (b *verifiedBlob) Read(buffer []byte) (int, error) {
	if err := b.ctx.Err(); err != nil {
		return 0, err
	}
	count, err := b.ReadCloser.Read(buffer)
	b.verifier.Write(buffer[:count]) //nolint:errcheck // a hash never fails
	if err == io.EOF && !b.verifier.Verified() {
		return count, errdefs.Errorf(errdefs.ErrIntegrity, "%s is damaged: write the OCI layout again, in an empty folder", b.name)
	}
	return count, err
}
