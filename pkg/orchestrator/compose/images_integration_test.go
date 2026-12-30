//go:build integration

package compose_test

import (
	"context"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/orchestrator/orchestratortest"
	"github.com/sntns/nemo/pkg/target"
)

// Someone gives the tag of an image that nemo loaded to another image: the image is
// not taken for the other one, and is loaded again.
func TestLoadImageAfterTagMoved(t *testing.T) {
	env := newDockerEnv(t)
	// This test failed once, without a known cause: an image was left at the end.
	env.logEventsOnFailure()
	shop := env.openStack("shop")
	machine, err := shop.GetMachine(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	apiImage := orchestratortest.NewImage(t, "registry.invalid/shop/api", machine.Platform)
	otherImage := orchestratortest.NewImage(t, "registry.invalid/shop/other", machine.Platform)
	for _, image := range []target.Image{apiImage, otherImage} {
		if err := shop.LoadImage(t.Context(), image, func(int64) {}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = shop.RemoveImage(context.Background(), image.Name) })
	}
	loadedImages, err := shop.FindImages(t.Context(), []string{apiImage.Name, otherImage.Name})
	if err != nil {
		t.Fatal(err)
	}
	inspectedImage, err := env.dockerClient.ImageInspect(t.Context(), loadedImages[apiImage.Name])
	if err != nil {
		t.Fatal(err)
	}
	if len(inspectedImage.RepoTags) != 1 || !strings.HasPrefix(inspectedImage.RepoTags[0], "registry.invalid/shop/api:nemo-") {
		t.Fatalf("expected one tag of nemo, got %v", inspectedImage.RepoTags)
	}

	_, err = env.dockerClient.ImageTag(t.Context(), client.ImageTagOptions{
		Source: loadedImages[otherImage.Name],
		Target: inspectedImage.RepoTags[0],
	})
	if err != nil {
		t.Fatal(err)
	}
	foundImages, err := shop.FindImages(t.Context(), []string{apiImage.Name})
	if err != nil {
		t.Fatal(err)
	}
	if len(foundImages) > 0 {
		t.Errorf("expected the image not to be found once its tag moved, got %v", foundImages)
	}

	if err := shop.LoadImage(t.Context(), apiImage, func(int64) {}); err != nil {
		t.Fatal(err)
	}
	containerID := env.createContainer(client.ContainerCreateOptions{
		Name:   "shop_api",
		Config: &container.Config{Image: loadedImages[apiImage.Name]},
	})
	if err := shop.RemoveImage(t.Context(), apiImage.Name); !errdefs.IsConflict(err) {
		t.Errorf("expected a conflict while a container has the image, got %v", err)
	}
	env.removeContainer(containerID)
	if err := shop.RemoveImage(t.Context(), apiImage.Name); err != nil {
		t.Errorf("expected the image to be removed, got %v", err)
	}
	remainingImages, err := env.dockerClient.ImageList(t.Context(), client.ImageListOptions{
		All:     true,
		Filters: client.Filters{}.Add("reference", "registry.invalid/shop/api"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(remainingImages.Items) > 0 {
		t.Errorf("expected no image left, got %+v", remainingImages.Items)
	}
}
