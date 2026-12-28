package convert

import (
	"fmt"
	"net/netip"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/docker"
	"github.com/sntns/nemo/next/pkg/labels"
)

// Network converts a network of the project.
func Network(networkConfig types.NetworkConfig, installationLabels map[string]string) (docker.NetworkSpec, error) {
	options := client.NetworkCreateOptions{
		Driver:     networkConfig.Driver,
		Options:    networkConfig.DriverOpts,
		Labels:     labels.Merge(networkConfig.Labels, installationLabels),
		Internal:   networkConfig.Internal,
		Attachable: networkConfig.Attachable,
		Scope:      "swarm",
	}
	if options.Driver == "" {
		// Without a driver, Docker creates a bridge, which a service cannot be on.
		options.Driver = "overlay"
	}

	if networkConfig.Ipam.Driver != "" || len(networkConfig.Ipam.Options) > 0 || len(networkConfig.Ipam.Config) > 0 {
		options.IPAM = &network.IPAM{
			Driver:  networkConfig.Ipam.Driver,
			Options: networkConfig.Ipam.Options,
		}
	}
	for _, pool := range networkConfig.Ipam.Config {
		ipamConfig := network.IPAMConfig{}
		if pool.Subnet != "" {
			subnet, err := netip.ParsePrefix(pool.Subnet)
			if err != nil {
				return docker.NetworkSpec{}, fmt.Errorf("subnet: %w", err)
			}
			ipamConfig.Subnet = subnet
		}
		if pool.IPRange != "" {
			ipRange, err := netip.ParsePrefix(pool.IPRange)
			if err != nil {
				return docker.NetworkSpec{}, fmt.Errorf("ip_range: %w", err)
			}
			ipamConfig.IPRange = ipRange
		}
		if pool.Gateway != "" {
			gateway, err := netip.ParseAddr(pool.Gateway)
			if err != nil {
				return docker.NetworkSpec{}, fmt.Errorf("gateway: %w", err)
			}
			ipamConfig.Gateway = gateway
		}
		options.IPAM.Config = append(options.IPAM.Config, ipamConfig)
	}

	return docker.NetworkSpec{
		Name:    networkConfig.Name,
		Options: options,
	}, nil
}
