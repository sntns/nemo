package installer

import (
	"testing"

	"github.com/cnabio/cnab-go/bundle"
	"github.com/cnabio/cnab-to-oci/relocation"
	"github.com/stretchr/testify/assert"

	"github.com/sntns/nemo/pkg/cnab"
)

const (
	digestGill = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
	digestWeb  = "sha256:2222222222222222222222222222222222222222222222222222222222222222"
)

func operationWith(images map[string]bundle.Image, relocation relocation.ImageRelocationMap) Operation {
	return Operation{
		Bundle: cnab.ExtendedBundle{Bundle: bundle.Bundle{
			InvocationImages: []bundle.InvocationImage{{BaseImage: bundle.BaseImage{Image: "ghcr.io/sntns/gill:0.17.0", Digest: digestGill}}},
			Images:           images,
		}},
		Relocation: relocation,
	}
}

func TestCleaningKeepsTheImagesOfTheBundleWhereTheyWereRelocated(t *testing.T) {
	operation := operationWith(
		map[string]bundle.Image{"web": {BaseImage: bundle.BaseImage{Image: "registry.example/web:1"}}},
		relocation.ImageRelocationMap{
			"ghcr.io/sntns/gill:0.17.0": "localhost:5000/ci/app@" + digestGill,
			"registry.example/web:1":    "localhost:5000/ci/app@" + digestWeb,
		},
	)
	assert.Equal(t, Cleaning{
		Repositories: []string{"localhost:5000/ci/app"},
		Keep:         []string{"localhost:5000/ci/app@" + digestGill, "localhost:5000/ci/app@" + digestWeb},
	}, operation.cleaning(false))
	assert.Equal(t, Cleaning{Repositories: []string{"localhost:5000/ci/app"}}, operation.cleaning(true), "a purge keeps none")
}

func TestCleaningPinsAnImageRelocatedByTagByItsDigest(t *testing.T) {
	operation := operationWith(
		map[string]bundle.Image{"web": {BaseImage: bundle.BaseImage{Image: "nginx:1.29", Digest: digestWeb}}},
		relocation.ImageRelocationMap{"nginx:1.29": "localhost:5000/ci/web:1.29"},
	)
	assert.Equal(t, Cleaning{
		Repositories: []string{"localhost:5000/ci/web"},
		Keep:         []string{"localhost:5000/ci/web@" + digestWeb},
	}, operation.cleaning(false))
}

func TestCleaningLeavesTheImagesNotRelocated(t *testing.T) {
	operation := operationWith(map[string]bundle.Image{"web": {BaseImage: bundle.BaseImage{Image: "busybox:1.37", Digest: digestWeb}}}, nil)
	assert.Equal(t, Cleaning{}, operation.cleaning(false), "public images another installation may run")
	assert.Equal(t, Cleaning{}, operation.cleaning(true), "not even with purge")
}

func TestCleaningLeavesARepositoryWhoseCurrentVersionCantBeTold(t *testing.T) {
	operation := operationWith(map[string]bundle.Image{
		"web":    {BaseImage: bundle.BaseImage{Image: "nginx:1.29", Digest: digestWeb}},
		"worker": {BaseImage: bundle.BaseImage{Image: "nginx:latest"}},
	}, relocation.ImageRelocationMap{
		"ghcr.io/sntns/gill:0.17.0": "localhost:5000/ci/gill@" + digestGill,
		"nginx:1.29":                "localhost:5000/ci/nginx@" + digestWeb,
		"nginx:latest":              "localhost:5000/ci/nginx:latest",
	})
	assert.Equal(t, []string{"localhost:5000/ci/gill"}, operation.cleaning(false).Repositories, "nginx has an image without its digest")
}

func TestCleaningArgsAreThoseOfGillClean(t *testing.T) {
	cleaning := Cleaning{
		Repositories: []string{"localhost:5000/ci/app"},
		Keep:         []string{"localhost:5000/ci/app@" + digestWeb},
		Volumes:      []string{"demo_data"},
		VolumeLabels: map[string]string{"io.nemo.stack": "demo"},
	}
	assert.Equal(t, []string{
		"clean", "--repository", "localhost:5000/ci/app", "--keep", "localhost:5000/ci/app@" + digestWeb,
		"--volume", "demo_data", "--volume-label", "io.nemo.stack=demo",
	}, cleaning.Args())
}

func TestCleaningOfImagesLoadedUnderTheirOwnName(t *testing.T) {
	operation := operationWith(
		map[string]bundle.Image{"web": {BaseImage: bundle.BaseImage{Image: "busybox:1.37", Digest: digestWeb}}},
		relocation.ImageRelocationMap{"busybox:1.37": "docker.io/library/busybox:sha256-2222222222222222222222222222222222222222222222222222222222222222"},
	)
	assert.Equal(t, Cleaning{
		Repositories: []string{"docker.io/library/busybox"},
		Loaded:       []string{"docker.io/library/busybox"},
		Keep:         []string{"docker.io/library/busybox@" + digestWeb},
	}, operation.cleaning(false), "the repository is another's too: only the tags nemo gave go")
	assert.Equal(t, []string{"clean", "--repository", "docker.io/library/busybox", "--loaded", "docker.io/library/busybox", "--keep", "docker.io/library/busybox@" + digestWeb}, operation.cleaning(false).Args())
}
