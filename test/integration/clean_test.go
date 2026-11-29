//go:build integration

package integration

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"slices"
	"strconv"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sntns/nemo/pkg/docker"
	"github.com/sntns/nemo/pkg/installer"
)

// Two versions of a repository on the daemon, each known only by its digest,
// as a node holds the images Swarm pulled for a service: the old one goes,
// unless a container uses it, the current one stays; a volume goes unless a
// container mounts it.
func TestClean_removesTheOldVersionsButWhatIsKeptOrUsed(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	connection, err := docker.Connect(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { connection.Close() })
	api := connection.API()

	port := freePort(t)
	require.NoError(t, connection.ImageEnsure(ctx, "registry:3", "", ""))
	registry := run(t, api, client.ContainerCreateOptions{
		Image: "registry:3",
		HostConfig: &container.HostConfig{PortBindings: network.PortMap{
			network.MustParsePort("5000/tcp"): {{HostPort: strconv.Itoa(port)}},
		}},
	})
	require.NoError(t, startContainer(t, api, registry))

	suffix := make([]byte, 3)
	_, _ = rand.Read(suffix)
	repository := fmt.Sprintf("localhost:%d/clean%s/app", port, hex.EncodeToString(suffix))
	old := publishByDigest(t, connection, repository, "old")
	current := publishByDigest(t, connection, repository, "current")
	t.Cleanup(func() {
		for _, image := range []string{old, current} {
			_, _ = api.ImageRemove(ctx, image, client.ImageRemoveOptions{Force: true})
		}
	})

	volume := "itclean" + hex.EncodeToString(suffix)
	_, err = api.VolumeCreate(ctx, client.VolumeCreateOptions{Name: volume})
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = api.VolumeRemove(ctx, volume, client.VolumeRemoveOptions{Force: true}) })
	user := run(t, api, client.ContainerCreateOptions{
		Image:      old,
		HostConfig: &container.HostConfig{Mounts: []mount.Mount{{Type: mount.TypeVolume, Source: volume, Target: "/data"}}},
	})

	cleaning := installer.Cleaning{Repositories: []string{repository}, Keep: []string{current}, Volumes: []string{volume}}
	cleaned, err := connection.Clean(ctx, cleaning)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{old, volume}, cleaned.InUse, "what a stopped container uses stays")
	assert.Empty(t, cleaned.Removed)

	_, err = api.ContainerRemove(ctx, user, client.ContainerRemoveOptions{})
	require.NoError(t, err)
	cleaned, err = connection.Clean(ctx, cleaning)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{old, volume}, cleaned.Removed)
	assert.Equal(t, []string{current}, references(t, api, repository), "the current version alone stays")
	_, err = api.VolumeInspect(ctx, volume, client.VolumeInspectOptions{})
	assert.True(t, docker.IsNotFound(err), "the volume is gone")
}

// run creates a container the test removes at its end.
func run(t *testing.T, api client.APIClient, options client.ContainerCreateOptions) string {
	t.Helper()
	created, err := api.ContainerCreate(t.Context(), options)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = api.ContainerRemove(t.Context(), created.ID, client.ContainerRemoveOptions{Force: true})
	})
	return created.ID
}

func startContainer(t *testing.T, api client.APIClient, id string) error {
	t.Helper()
	_, err := api.ContainerStart(t.Context(), id, client.ContainerStartOptions{})
	return err
}

// publishByDigest pushes an image of its own to the repository and pulls it
// back by its digest alone: the daemon then knows it by that digest only.
func publishByDigest(t *testing.T, connection *docker.Client, repository, version string) string {
	t.Helper()
	ctx, api := t.Context(), connection.API()
	require.NoError(t, connection.ImageEnsure(ctx, "busybox:1.37", "", ""))
	base := run(t, api, client.ContainerCreateOptions{Image: "busybox:1.37"})
	tag := repository + ":" + version
	_, err := api.ContainerCommit(ctx, base, client.ContainerCommitOptions{Reference: tag, Changes: []string{"LABEL it.clean.version=" + version}})
	require.NoError(t, err)

	var pushed error
	for attempt := 0; attempt < 10; attempt++ {
		var response client.ImagePushResponse
		if response, pushed = api.ImagePush(ctx, tag, client.ImagePushOptions{RegistryAuth: "e30="}); pushed == nil {
			if pushed = response.Wait(ctx); pushed == nil {
				break
			}
		}
	}
	require.NoError(t, pushed, "pushing %s, the registry starting meanwhile", tag)
	inspected, err := api.ImageInspect(ctx, tag)
	require.NoError(t, err)
	digested := ""
	for _, name := range inspected.RepoDigests {
		if len(name) > len(repository) && name[:len(repository)+1] == repository+"@" {
			digested = name
		}
	}
	require.NotEmpty(t, digested, "the digest of %s", tag)

	_, err = api.ImageRemove(ctx, tag, client.ImageRemoveOptions{Force: true})
	require.NoError(t, err)
	require.NoError(t, connection.ImageEnsure(ctx, digested, "always", ""))
	return digested
}

// references are the references of the repository on the daemon.
func references(t *testing.T, api client.APIClient, repository string) []string {
	t.Helper()
	listed, err := api.ImageList(t.Context(), client.ImageListOptions{})
	require.NoError(t, err)
	var found []string
	for _, summary := range listed.Items {
		for _, name := range slices.Concat(summary.RepoDigests, summary.RepoTags) {
			if len(name) > len(repository) && (name[:len(repository)+1] == repository+"@" || name[:len(repository)+1] == repository+":") {
				found = append(found, name)
			}
		}
	}
	slices.Sort(found)
	return slices.Compact(found)
}
