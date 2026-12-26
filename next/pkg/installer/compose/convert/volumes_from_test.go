package convert_test

import (
	"slices"
	"testing"

	"github.com/compose-spec/compose-go/v2/types"

	"github.com/sntns/nemo/next/pkg/installer/compose/convert"
)

// Docker takes the volumes of a container, and a compose document names a service.
func TestServiceVolumesFrom(t *testing.T) {
	tests := []struct {
		volumesFrom string
		expected    string
	}{
		{volumesFrom: "proxy", expected: "shop-proxy-1"},
		{volumesFrom: "proxy:ro", expected: "shop-proxy-1:ro"},
		{volumesFrom: "container:backup", expected: "backup"},
		{volumesFrom: "container:backup:ro", expected: "backup:ro"},
	}
	for _, tc := range tests {
		t.Run(tc.volumesFrom, func(t *testing.T) {
			project := &types.Project{Name: "shop"}
			service := types.ServiceConfig{
				Name: "api",
			}
			service.Image = "registry.example/api:1.2"
			service.VolumesFrom = []string{tc.volumesFrom}
			serviceSpec, err := convert.Service(project, service, nil)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(serviceSpec.Host.VolumesFrom, []string{tc.expected}) {
				t.Errorf("expected %s, got %v", tc.expected, serviceSpec.Host.VolumesFrom)
			}
		})
	}
}
