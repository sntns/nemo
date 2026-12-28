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

// Network converts a network of the project. networkKey is its key in the compose
// document.
func Network(networkKey string, networkConfig types.NetworkConfig, installationLabels map[string]string) (docker.NetworkSpec, error) {
	options := client.NetworkCreateOptions{
		Driver:     networkConfig.Driver,
		Options:    networkConfig.DriverOpts,
		Labels:     labels.Merge(networkConfig.Labels, installationLabels, map[string]string{NetworkLabel: networkKey}),
		Internal:   networkConfig.Internal,
		Attachable: networkConfig.Attachable,
		EnableIPv4: networkConfig.EnableIPv4,
		EnableIPv6: networkConfig.EnableIPv6,
	}

	if networkConfig.Ipam.Driver != "" || len(networkConfig.Ipam.Options) > 0 || len(networkConfig.Ipam.Config) > 0 {
		options.IPAM = &network.IPAM{
			Driver:  networkConfig.Ipam.Driver,
			Options: networkConfig.Ipam.Options,
		}
	}
	for _, pool := range networkConfig.Ipam.Config {
		ipamConfig := network.IPAMConfig{AuxAddress: map[string]netip.Addr{}}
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
		for hostName, auxiliaryAddress := range pool.AuxiliaryAddresses {
			address, err := netip.ParseAddr(auxiliaryAddress)
			if err != nil {
				return docker.NetworkSpec{}, fmt.Errorf("aux_addresses: %w", err)
			}
			ipamConfig.AuxAddress[hostName] = address
		}
		options.IPAM.Config = append(options.IPAM.Config, ipamConfig)
	}

	return docker.NetworkSpec{
		Name:    networkConfig.Name,
		Options: options,
	}, nil
}
