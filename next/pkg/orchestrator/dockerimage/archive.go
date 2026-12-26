package dockerimage

import (
	"archive/tar"
	"encoding/json"
	"io"
	"path"
	"strings"

	"github.com/opencontainers/go-digest"
	specs "github.com/opencontainers/image-spec/specs-go"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/sntns/nemo/next/pkg/target"
)

// writeArchive writes an image as docker save does. The archive is an OCI layout,
// which the containerd store reads. It also has the manifest.json that the older
// store reads. The archive has only one platform of the image. taggedName is the name
// that Docker gives to the image: REPOSITORY:TAG.
func writeArchive(output io.Writer, image target.Image, taggedName string) error {
	archive := tar.NewWriter(output)

	for _, blob := range image.Blobs() {
		content, err := blob.Open()
		if err != nil {
			return err
		}
		err = writeArchiveFile(archive, buildBlobPath(blob), blob.Size, content)
		content.Close()
		if err != nil {
			return err
		}
	}

	layout, err := json.Marshal(ocispec.ImageLayout{Version: ocispec.ImageLayoutVersion})
	if err != nil {
		return err
	}
	err = writeArchiveFile(archive, ocispec.ImageLayoutFile, int64(len(layout)), strings.NewReader(string(layout)))
	if err != nil {
		return err
	}

	rootManifest := image.Manifests[0]
	tag := taggedName[strings.LastIndex(taggedName, ":")+1:]
	index, err := json.Marshal(ocispec.Index{
		Versioned: specs.Versioned{SchemaVersion: 2},
		MediaType: ocispec.MediaTypeImageIndex,
		Manifests: []ocispec.Descriptor{
			{
				MediaType: rootManifest.MediaType,
				Digest:    digest.Digest(rootManifest.Digest),
				Size:      rootManifest.Size,
				Annotations: map[string]string{
					"io.containerd.image.name": taggedName,
					ocispec.AnnotationRefName:  tag,
				},
			},
		},
	})
	if err != nil {
		return err
	}
	err = writeArchiveFile(archive, ocispec.ImageIndexFile, int64(len(index)), strings.NewReader(string(index)))
	if err != nil {
		return err
	}

	var layerPaths []string
	for _, layer := range image.Layers {
		layerPaths = append(layerPaths, buildBlobPath(layer))
	}
	savedImages, err := json.Marshal([]map[string]any{
		{
			"Config":   buildBlobPath(image.Config),
			"RepoTags": []string{taggedName},
			"Layers":   layerPaths,
		},
	})
	if err != nil {
		return err
	}
	err = writeArchiveFile(archive, "manifest.json", int64(len(savedImages)), strings.NewReader(string(savedImages)))
	if err != nil {
		return err
	}

	return archive.Close()
}

func writeArchiveFile(archive *tar.Writer, name string, size int64, content io.Reader) error {
	header := &tar.Header{
		Name: name,
		Mode: 0o644,
		Size: size,
	}
	if err := archive.WriteHeader(header); err != nil {
		return err
	}
	_, err := io.Copy(archive, content)
	return err
}

func buildBlobPath(blob target.Blob) string {
	blobDigest := digest.Digest(blob.Digest)
	return path.Join(ocispec.ImageBlobsDir, blobDigest.Algorithm().String(), blobDigest.Encoded())
}
