//go:build integration

package compose_test

import (
	"errors"
	"maps"
	"testing"
	"time"

	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/target"
)

// maxConflictDuration is how long a removal may take to say that something is used: it
// does not try again.
const maxConflictDuration = 5 * time.Second

func TestRemoveVolumeInUse(t *testing.T) {
	env := newDockerEnv(t)
	shop := env.openStack("shop")
	declaredVolume := target.Volume{
		Name: "shop_data",
		Hash: "sha256:1",
		Options: map[string]string{
			"type":   "tmpfs",
			"device": "tmpfs",
			"o":      "size=1m",
		},
	}
	if err := shop.CreateVolume(t.Context(), declaredVolume); err != nil {
		t.Fatal(err)
	}
	inspections, err := shop.InspectVolumes(t.Context(), []target.Volume{declaredVolume})
	if err != nil {
		t.Fatal(err)
	}
	if inspections[0].Volume.Driver != "" {
		t.Errorf("expected no driver, as it was declared, got %s", inspections[0].Volume.Driver)
	}
	if !maps.Equal(inspections[0].Volume.Options, declaredVolume.Options) {
		t.Errorf("expected the options %v, got %v", declaredVolume.Options, inspections[0].Volume.Options)
	}
	blogOptions := newContainerOptions("", target.Attachment{Stack: "blog", Installation: "blog", Service: "blog"})
	blogOptions.HostConfig.Mounts = []mount.Mount{
		{
			Type:   mount.TypeVolume,
			Source: "shop_data",
			Target: "/data",
		},
	}
	blogID := env.createContainer(blogOptions)

	removeStart := time.Now()
	err = shop.RemoveVolume(t.Context(), "shop_data")
	if !errors.Is(err, errdefs.ErrConflict) {
		t.Errorf("expected a conflict while a container has the volume, got %v", err)
	}
	if removeDuration := time.Since(removeStart); removeDuration > maxConflictDuration {
		t.Errorf("expected the conflict at once, got it after %s", removeDuration)
	}

	env.removeContainer(blogID)
	if err := shop.RemoveVolume(t.Context(), "shop_data"); err != nil {
		t.Errorf("expected the volume to be removed, got %v", err)
	}
	if err := shop.RemoveVolume(t.Context(), "shop_data"); err != nil {
		t.Errorf("expected no error for a volume that is gone, got %v", err)
	}
}

func TestRemoveImageInUse(t *testing.T) {
	env := newDockerEnv(t)
	shop := env.openStack("shop")
	baseID := env.createContainer(newContainerOptions("", target.Attachment{Service: "base"}))
	_, err := env.dockerClient.ContainerCommit(t.Context(), baseID, client.ContainerCommitOptions{
		Reference: "shop/api:1",
		Changes:   []string{"LABEL of=shop"},
	})
	if err != nil {
		t.Fatal(err)
	}
	blogOptions := newContainerOptions("", target.Attachment{Stack: "blog", Installation: "blog", Service: "blog"})
	blogOptions.Config.Image = "shop/api:1"
	blogID := env.createContainer(blogOptions)

	removeStart := time.Now()
	err = shop.RemoveImage(t.Context(), "shop/api:1")
	if !errors.Is(err, errdefs.ErrConflict) {
		t.Errorf("expected a conflict while a container has the image, got %v", err)
	}
	if removeDuration := time.Since(removeStart); removeDuration > maxConflictDuration {
		t.Errorf("expected the conflict at once, got it after %s", removeDuration)
	}

	env.removeContainer(blogID)
	if err := shop.RemoveImage(t.Context(), "shop/api:1"); err != nil {
		t.Errorf("expected the image to be removed, got %v", err)
	}
	if err := shop.RemoveImage(t.Context(), "shop/api:1"); err != nil {
		t.Errorf("expected no error for an image that is gone, got %v", err)
	}
	if _, err := env.dockerClient.ImageInspect(t.Context(), "shop/api:1"); !errdefs.IsNotFound(err) {
		t.Errorf("expected the image not to be found, got %v", err)
	}
}
