package docker_test

import (
	"context"
	"testing"

	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/docker"
)

// networkListDocker is a Docker that has these networks. It returns them for any
// name, as Docker does for a part of their name.
type networkListDocker struct {
	client.APIClient
	networkNames []string
}

func (d *networkListDocker) NetworkList(context.Context, client.NetworkListOptions) (client.NetworkListResult, error) {
	listResult := client.NetworkListResult{}
	for _, networkName := range d.networkNames {
		listResult.Items = append(listResult.Items, network.Summary{
			Network: network.Network{Name: networkName},
		})
	}
	return listResult, nil
}

func TestNetworkFind(t *testing.T) {
	tests := []struct {
		name         string
		networkNames []string
		expected     bool
	}{
		{
			name:         "a network of that name, after a longer one",
			networkNames: []string{"shop_default_private", "shop_default"},
			expected:     true,
		},
		{
			name:         "only a longer name",
			networkNames: []string{"shop_default_private"},
			expected:     false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dockerClient := docker.New(&networkListDocker{networkNames: tc.networkNames})

			foundNetwork, err := dockerClient.NetworkFind(t.Context(), "shop_default")
			if err != nil {
				t.Fatal(err)
			}
			if !tc.expected {
				if foundNetwork != nil {
					t.Errorf("expected no network, got %s", foundNetwork.Name)
				}
				return
			}
			if foundNetwork == nil {
				t.Fatal("expected the network, got none")
			}
			if foundNetwork.Name != "shop_default" {
				t.Errorf("expected shop_default, got %s", foundNetwork.Name)
			}
		})
	}
}
