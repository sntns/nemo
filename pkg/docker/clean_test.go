package docker

import (
	"testing"

	"github.com/moby/moby/api/types/image"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sntns/nemo/pkg/installer"
)

const (
	digestOld = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
	digestNew = "sha256:2222222222222222222222222222222222222222222222222222222222222222"
	digestApp = "sha256:3333333333333333333333333333333333333333333333333333333333333333"
)

func TestStaleReferencesAreThoseOfTheCleanedRepositoriesNotKept(t *testing.T) {
	images := []image.Summary{
		{RepoDigests: []string{"localhost:5000/ci/service@" + digestOld}},
		{RepoDigests: []string{"localhost:5000/ci/service@" + digestNew}},
		{RepoDigests: []string{"localhost:5000/ci/other@" + digestApp}},
	}
	stale, err := staleReferences(images, installer.Cleaning{
		Repositories: []string{"localhost:5000/ci/service"},
		Keep:         []string{"localhost:5000/ci/service@" + digestNew},
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"localhost:5000/ci/service@" + digestOld}, stale, "the old version alone, another repository untouched")
}

func TestAnImageKeptByOneDigestKeepsAllItsReferences(t *testing.T) {
	images := []image.Summary{{
		RepoDigests: []string{"busybox@" + digestNew},
		RepoTags:    []string{"busybox:1.37"},
	}}
	stale, err := staleReferences(images, installer.Cleaning{Repositories: []string{"busybox"}, Keep: []string{"docker.io/library/busybox@" + digestNew}})
	require.NoError(t, err)
	assert.Empty(t, stale, "the short and the full names of a repository are one")
}

func TestAnImageKeptInOneRepositoryKeepsItsReferencesThere(t *testing.T) {
	images := []image.Summary{{
		RepoDigests: []string{"localhost:5000/ci/data@" + digestNew},
		RepoTags:    []string{"localhost:5000/ci/control:1", "localhost:5000/ci/data:1"},
	}}
	stale, err := staleReferences(images, installer.Cleaning{
		Repositories: []string{"localhost:5000/ci/control"},
		Keep:         []string{"localhost:5000/ci/control@" + digestNew},
	})
	require.NoError(t, err)
	assert.Empty(t, stale, "as the containerd image store lists an image of two repositories, with one of their digests")
}

func TestAnImageAnotherRepositoryKnowsLosesOnlyTheCleanedReferences(t *testing.T) {
	images := []image.Summary{{
		RepoDigests: []string{"localhost:5000/ci/service@" + digestOld, "registry.example/app@" + digestOld},
		RepoTags:    []string{"localhost:5000/ci/service:1", "registry.example/app:1"},
	}}
	stale, err := staleReferences(images, installer.Cleaning{Repositories: []string{"localhost:5000/ci/service"}})
	require.NoError(t, err)
	assert.Equal(t, []string{"localhost:5000/ci/service:1", "localhost:5000/ci/service@" + digestOld}, stale)
}

func TestAReferenceListedTwiceIsRemovedOnce(t *testing.T) {
	images := []image.Summary{{
		RepoDigests: []string{"localhost:5000/ci/service@" + digestOld},
		RepoTags:    []string{"localhost:5000/ci/service@" + digestOld},
	}}
	stale, err := staleReferences(images, installer.Cleaning{Repositories: []string{"localhost:5000/ci/service"}})
	require.NoError(t, err)
	assert.Equal(t, []string{"localhost:5000/ci/service@" + digestOld}, stale, "as the containerd image store lists it")
}

func TestARepositoryThatIsNoReferenceIsAnError(t *testing.T) {
	_, err := staleReferences(nil, installer.Cleaning{Repositories: []string{"Not A Repository"}})
	require.Error(t, err)
}

func TestALoadedRepositoryLosesOnlyTheTagsNemoGaveIt(t *testing.T) {
	images := []image.Summary{
		{RepoDigests: []string{"busybox@" + digestApp}, RepoTags: []string{"busybox:1.37"}},
		{RepoTags: []string{"busybox:sha256-1111111111111111111111111111111111111111111111111111111111111111"}},
		{RepoTags: []string{"busybox:sha256-2222222222222222222222222222222222222222222222222222222222222222"}},
	}
	cleaning := installer.Cleaning{Repositories: []string{"busybox"}, Loaded: []string{"busybox"}, Keep: []string{"docker.io/library/busybox@" + digestNew}}
	stale, err := staleReferences(images, cleaning)
	require.NoError(t, err)
	assert.Equal(t, []string{"docker.io/library/busybox:sha256-1111111111111111111111111111111111111111111111111111111111111111"}, stale, "the old version nemo loaded, not the image pulled by its tag")

	cleaning.Keep = nil
	stale, err = staleReferences(images, cleaning)
	require.NoError(t, err)
	assert.Equal(t, []string{
		"docker.io/library/busybox:sha256-1111111111111111111111111111111111111111111111111111111111111111",
		"docker.io/library/busybox:sha256-2222222222222222222222222222222222222222222222222222222222222222",
	}, stale, "a purge takes all nemo loaded, still not the image pulled by its tag")
}
