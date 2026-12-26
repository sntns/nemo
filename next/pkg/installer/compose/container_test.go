package compose

import (
	"slices"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
)

// A new container takes the anonymous volumes of the old one, and not a volume
// that the project does not have any more.
func TestInheritAnonymousVolumes(t *testing.T) {
	oldContainer := container.InspectResponse{
		Config: &container.Config{
			Volumes: map[string]struct{}{"/var/lib/db": {}},
		},
		Mounts: []container.MountPoint{
			{Type: mount.TypeVolume, Name: "3f2a", Destination: "/var/lib/db"},
			{Type: mount.TypeVolume, Name: "9c1d", Destination: "/cache"},
			{Type: mount.TypeVolume, Name: "shop_old", Destination: "/old"},
			{Type: mount.TypeVolume, Name: "shop_data", Destination: "/data"},
		},
	}
	serviceMounts := []mount.Mount{
		{Type: mount.TypeVolume, Target: "/cache"},
		{Type: mount.TypeVolume, Source: "shop_new", Target: "/data"},
	}

	mounts := inheritAnonymousVolumes(serviceMounts, oldContainer)

	expectedMounts := []mount.Mount{
		{Type: mount.TypeVolume, Source: "9c1d", Target: "/cache"},
		{Type: mount.TypeVolume, Source: "shop_new", Target: "/data"},
		{Type: mount.TypeVolume, Source: "3f2a", Target: "/var/lib/db"},
	}
	if !slices.Equal(mounts, expectedMounts) {
		t.Errorf("expected the mounts %+v, got %+v", expectedMounts, mounts)
	}
	if serviceMounts[0].Source != "" {
		t.Error("expected the spec of the service not to change")
	}
}
