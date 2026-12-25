package oci

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/layout"
	"github.com/google/go-containerregistry/pkg/v1/match"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/partial"
	"github.com/moby/sys/atomicwriter"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/sntns/nemo/next/pkg/errdefs"
)

// writeIndex writes an index with everything that it refers to. If the layout
// has another index with this tag, the new one replaces it.
func (f layoutFolder) writeIndex(index v1.ImageIndex, tag string) error {
	// Refuse the symbolic links: nemo would write in the file or in the folder of
	// the link, which is not in the layout.
	names := []string{"oci-layout", "index.json", "blobs", "blobs/sha256"}
	for _, name := range names {
		info, err := os.Lstat(filepath.Join(string(f.path), name))
		if err == nil && info.Mode()&fs.ModeSymlink != 0 {
			return errdefs.Errorf(errdefs.ErrInvalid, "%s is a symbolic link, which is not allowed in an OCI layout", name)
		}
	}
	blobs, err := os.ReadDir(filepath.Join(string(f.path), "blobs", "sha256"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for _, blob := range blobs {
		if blob.Type()&fs.ModeSymlink != 0 {
			return errdefs.Errorf(errdefs.ErrInvalid, "blobs/sha256/%s is a symbolic link, which is not allowed in an OCI layout", blob.Name())
		}
	}

	if err := f.removeDamagedBlobs(index); err != nil {
		return err
	}

	// Without index.json, the folder is not a layout yet. Write an empty one first,
	// which is a valid layout even if the next step fails.
	_, err = layout.FromPath(string(f.path))
	if errors.Is(err, fs.ErrNotExist) {
		if err := f.writeIndexFile(empty.Index); err != nil {
			return err
		}
	}
	if err := f.path.WriteIndex(index); err != nil {
		return err
	}

	currentIndex, err := f.path.ImageIndex()
	if err != nil {
		return err
	}
	descriptor, err := partial.Descriptor(index)
	if err != nil {
		return err
	}
	descriptor.Annotations = map[string]string{ocispec.AnnotationRefName: tag}
	otherManifests := mutate.RemoveManifests(currentIndex, match.Name(tag))
	return f.writeIndexFile(mutate.AppendManifests(otherManifests, mutate.IndexAddendum{
		Add:        index,
		Descriptor: *descriptor,
	}))
}

// writeIndexFile replaces index.json, which has the tags of the layout. If nemo
// is killed, index.json is the former one or the new one, never a part of it.
// This is why nemo does not use layout.ReplaceIndex, which writes in the file.
func (f layoutFolder) writeIndexFile(index v1.ImageIndex) error {
	indexManifest, err := index.IndexManifest()
	if err != nil {
		return err
	}
	content, err := json.MarshalIndent(indexManifest, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(string(f.path), 0o755); err != nil {
		return err
	}
	return atomicwriter.WriteFile(filepath.Join(string(f.path), "index.json"), content, 0o644)
}

// removeDamagedBlobs removes the damaged files of the manifests and of the
// configs that nemo is going to write. A killed nemo may leave such files.
// go-containerregistry does not write a file that exists already, even if it is
// damaged. It does not leave a damaged layer, because it writes a layer in a
// temporary file, then renames this file.
func (f layoutFolder) removeDamagedBlobs(index v1.ImageIndex) error {
	indexManifest, err := index.IndexManifest()
	if err != nil {
		return err
	}
	for _, descriptor := range indexManifest.Manifests {
		if descriptor.MediaType.IsIndex() {
			nestedIndex, err := index.ImageIndex(descriptor.Digest)
			if err != nil {
				return err
			}
			if err := f.removeDamagedBlobs(nestedIndex); err != nil {
				return err
			}
			continue
		}
		if !descriptor.MediaType.IsImage() {
			continue
		}

		image, err := index.Image(descriptor.Digest)
		if err != nil {
			return err
		}
		imageManifest, err := image.Manifest()
		if err != nil {
			return err
		}
		for _, digest := range []v1.Hash{descriptor.Digest, imageManifest.Config.Digest} {
			_, err := f.readBlob(digest)
			if err == nil || errors.Is(err, fs.ErrNotExist) {
				continue
			}
			// If the command is canceled, the read of a good blob fails too.
			if err := f.ctx.Err(); err != nil {
				return err
			}
			if err := os.Remove(filepath.Join(string(f.path), "blobs", digest.Algorithm, digest.Hex)); err != nil {
				return err
			}
		}
	}
	return nil
}
