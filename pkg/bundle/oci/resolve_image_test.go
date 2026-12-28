package oci

import (
	"fmt"
	"testing"

	"github.com/google/go-containerregistry/pkg/v1/layout"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
)

// docker buildx writes the tag in index.json, and may write one image twice.
func TestResolveAnImageOfTwoTags(t *testing.T) {
	bench := newTestBench(t)
	descriptors, err := newLayoutFolder(t.Context(), bench.layoutPath("gill")).listManifests()
	if err != nil {
		t.Fatal(err)
	}
	for _, tag := range []string{"latest", "1.0.0"} {
		taggedDescriptor := descriptors[0]
		taggedDescriptor.Annotations = map[string]string{ocispec.AnnotationRefName: tag}
		if err := layout.Path(bench.layoutPath("gill")).AppendDescriptor(taggedDescriptor); err != nil {
			t.Fatal(err)
		}
	}

	for _, address := range []string{
		bench.layoutAddress("gill"),
		bench.layoutAddress("gill") + ":latest",
		bench.layoutAddress("gill") + ":1.0.0",
	} {
		resolvedImage, err := bench.ResolveImage(t.Context(), address)
		if err != nil {
			t.Fatal(err)
		}
		if resolvedImage.Digest != descriptors[0].Digest.String() {
			t.Errorf("%s: expected the digest of the first image, got %+v", address, resolvedImage)
		}
	}
	tags, err := bench.ListTags(t.Context(), bench.layoutAddress("gill"))
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(tags) != "[1.0.0 latest]" {
		t.Errorf("expected the tags 1.0.0 and latest, got %v", tags)
	}
}
