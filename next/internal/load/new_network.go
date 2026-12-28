package load

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"net/netip"
	"slices"

	"github.com/compose-spec/compose-go/v2/types"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/target"
)

// mergeManifestNetwork returns the network of a bundle with what the manifest says of
// it, as compose merges two documents. Only a driver is not merged: it comes with its
// options. hasDeclaredName is true if the bundle gives the network a name. gill gives the
// network the same name in Operation.newProject, in pkg/installer/project.go.
func mergeManifestNetwork(stackName, key string, declaredNetwork types.NetworkConfig, hasDeclaredName bool, manifestNetwork manifest.Network) types.NetworkConfig {
	if manifestNetwork.External != nil {
		// As for compose, the default name of an external network is its key.
		if !hasDeclaredName && *manifestNetwork.External && declaredNetwork.Name == stackName+"_"+key {
			declaredNetwork.Name = key
		} else if !hasDeclaredName && !*manifestNetwork.External && declaredNetwork.Name == key {
			declaredNetwork.Name = stackName + "_" + key
		}
		declaredNetwork.External = types.External(*manifestNetwork.External)
	}
	if manifestNetwork.Name != "" {
		declaredNetwork.Name = manifestNetwork.Name
	}
	if manifestNetwork.Driver != "" {
		declaredNetwork.Driver = manifestNetwork.Driver
		declaredNetwork.DriverOpts = manifestNetwork.Options
	} else if len(manifestNetwork.Options) > 0 {
		declaredNetwork.DriverOpts = labels.Merge(declaredNetwork.DriverOpts, manifestNetwork.Options)
	}
	if manifestNetwork.Internal != nil {
		declaredNetwork.Internal = *manifestNetwork.Internal
	}
	if manifestNetwork.Attachable != nil {
		declaredNetwork.Attachable = *manifestNetwork.Attachable
	}
	if manifestNetwork.EnableIPv4 != nil {
		declaredNetwork.EnableIPv4 = manifestNetwork.EnableIPv4
	}
	if manifestNetwork.EnableIPv6 != nil {
		declaredNetwork.EnableIPv6 = manifestNetwork.EnableIPv6
	}
	if manifestNetwork.IPAM != nil {
		declaredNetwork.Ipam = mergeManifestIPAM(declaredNetwork.Ipam, *manifestNetwork.IPAM)
	}
	if len(manifestNetwork.Labels) > 0 {
		declaredNetwork.Labels = labels.Merge(declaredNetwork.Labels, manifestNetwork.Labels)
	}
	return declaredNetwork
}

// mergeManifestIPAM returns the subnets of the manifest if it gives some. A subnet that
// the bundle also has keeps the settings that the manifest does not say.
func mergeManifestIPAM(declaredIPAM types.IPAMConfig, manifestIPAM manifest.IPAM) types.IPAMConfig {
	if manifestIPAM.Driver != "" {
		declaredIPAM.Driver = manifestIPAM.Driver
		declaredIPAM.Options = manifestIPAM.Options
	} else if len(manifestIPAM.Options) > 0 {
		declaredIPAM.Options = labels.Merge(declaredIPAM.Options, manifestIPAM.Options)
	}
	if len(manifestIPAM.Config) == 0 {
		return declaredIPAM
	}

	var pools []*types.IPAMPool
	for _, manifestPool := range manifestIPAM.Config {
		pool := types.IPAMPool{Subnet: manifestPool.Subnet}
		for _, declaredPool := range declaredIPAM.Config {
			if declaredPool != nil && declaredPool.Subnet == manifestPool.Subnet {
				pool = *declaredPool
			}
		}
		pool.IPRange = cmp.Or(manifestPool.IPRange, pool.IPRange)
		pool.Gateway = cmp.Or(manifestPool.Gateway, pool.Gateway)
		pool.AuxiliaryAddresses = labels.Merge(pool.AuxiliaryAddresses, manifestPool.AuxiliaryAddresses)
		pools = append(pools, &pool)
	}
	declaredIPAM.Config = pools
	return declaredIPAM
}

// newNetwork converts a network of the compose document into the one that nemo creates.
func newNetwork(declaredNetwork types.NetworkConfig) (target.Network, error) {
	network := target.Network{
		Name:       declaredNetwork.Name,
		Driver:     declaredNetwork.Driver,
		Internal:   declaredNetwork.Internal,
		Attachable: declaredNetwork.Attachable,
		EnableIPv4: declaredNetwork.EnableIPv4,
		EnableIPv6: declaredNetwork.EnableIPv6,
		IPAM: target.IPAM{
			Driver:  declaredNetwork.Ipam.Driver,
			Options: declaredNetwork.Ipam.Options,
		},
		Options: declaredNetwork.DriverOpts,
		Labels:  declaredNetwork.Labels,
	}
	if len(network.IPAM.Options) == 0 {
		network.IPAM.Options = nil // an empty map would change the hash
	}
	for i, declaredPool := range declaredNetwork.Ipam.Config {
		pool, err := newIPAMPool(declaredPool)
		if err != nil {
			return target.Network{}, fmt.Errorf("ipam.config[%d].%w", i, err)
		}
		network.IPAM.Pools = append(network.IPAM.Pools, pool)
	}
	network.Hash = hashNetwork(network)
	return network, nil
}

// newIPAMPool reads the addresses of a subnet of the compose document. Docker would refuse
// a wrong one too late, once the services are off the former network.
func newIPAMPool(declaredPool *types.IPAMPool) (target.IPAMPool, error) {
	var pool target.IPAMPool
	if declaredPool == nil {
		return pool, nil
	}
	if declaredPool.Subnet != "" {
		subnet, err := netip.ParsePrefix(declaredPool.Subnet)
		if err != nil {
			return target.IPAMPool{}, errdefs.Errorf(errdefs.ErrInvalid, "subnet: %q is not a subnet, such as 10.0.8.0/24", declaredPool.Subnet)
		}
		if subnet != subnet.Masked() {
			return target.IPAMPool{}, errdefs.Errorf(errdefs.ErrInvalid, "subnet: %s is the address of a host: use %s", subnet, subnet.Masked())
		}
		pool.Subnet = subnet
	}
	if declaredPool.IPRange != "" {
		ipRange, err := netip.ParsePrefix(declaredPool.IPRange)
		if err != nil {
			return target.IPAMPool{}, errdefs.Errorf(errdefs.ErrInvalid, "ip_range: %q is not a range of addresses, such as 10.0.8.128/25", declaredPool.IPRange)
		}
		if ipRange != ipRange.Masked() {
			return target.IPAMPool{}, errdefs.Errorf(errdefs.ErrInvalid, "ip_range: %s is the address of a host: use %s", ipRange, ipRange.Masked())
		}
		if pool.Subnet.IsValid() && (!pool.Subnet.Contains(ipRange.Addr()) || ipRange.Bits() < pool.Subnet.Bits()) {
			return target.IPAMPool{}, errdefs.Errorf(errdefs.ErrInvalid, "ip_range: %s is not in the subnet %s", ipRange, pool.Subnet)
		}
		pool.IPRange = ipRange
	}
	if declaredPool.Gateway != "" {
		gateway, err := netip.ParseAddr(declaredPool.Gateway)
		if err != nil {
			return target.IPAMPool{}, errdefs.Errorf(errdefs.ErrInvalid, "gateway: %q is not an IP address", declaredPool.Gateway)
		}
		if pool.Subnet.IsValid() && !pool.Subnet.Contains(gateway) {
			return target.IPAMPool{}, errdefs.Errorf(errdefs.ErrInvalid, "gateway: %s is not in the subnet %s", gateway, pool.Subnet)
		}
		pool.Gateway = gateway
	}
	for _, name := range slices.Sorted(maps.Keys(declaredPool.AuxiliaryAddresses)) {
		address, err := netip.ParseAddr(declaredPool.AuxiliaryAddresses[name])
		if err != nil {
			return target.IPAMPool{}, errdefs.Errorf(errdefs.ErrInvalid, "aux_addresses.%s: %q is not an IP address", name, declaredPool.AuxiliaryAddresses[name])
		}
		if pool.Subnet.IsValid() && !pool.Subnet.Contains(address) {
			return target.IPAMPool{}, errdefs.Errorf(errdefs.ErrInvalid, "aux_addresses.%s: %s is not in the subnet %s", name, address, pool.Subnet)
		}
		if pool.AuxiliaryAddresses == nil {
			pool.AuxiliaryAddresses = map[string]netip.Addr{}
		}
		pool.AuxiliaryAddresses[name] = address
	}
	return pool, nil
}

// listNetworkTexts returns the texts of a declaration, which may have variables.
func listNetworkTexts(declaredNetwork types.NetworkConfig) []string {
	texts := []string{declaredNetwork.Name, declaredNetwork.Driver, declaredNetwork.Ipam.Driver}
	texts = slices.AppendSeq(texts, maps.Values(declaredNetwork.DriverOpts))
	texts = slices.AppendSeq(texts, maps.Values(declaredNetwork.Labels))
	texts = slices.AppendSeq(texts, maps.Values(declaredNetwork.Ipam.Options))
	for _, pool := range declaredNetwork.Ipam.Config {
		if pool == nil {
			continue
		}
		texts = append(texts, pool.Subnet, pool.IPRange, pool.Gateway)
		texts = slices.AppendSeq(texts, maps.Values(pool.AuxiliaryAddresses))
	}
	return texts
}

// hashNetwork returns the hash of a declaration. It is in a label of the network
// on the target: if these bytes change, every installed network is recreated. The empty
// hash field is one of these bytes: do not remove it.
func hashNetwork(network target.Network) string {
	declaration, _ := json.Marshal(struct { //nolint:errcheck // it is data, which marshals
		Kind       string            `json:"kind"`
		Name       string            `json:"name"`
		Hash       string            `json:"hash"`
		Driver     string            `json:"driver,omitempty"`
		Internal   bool              `json:"internal,omitempty"`
		Options    map[string]string `json:"options,omitempty"`
		Attachable bool              `json:"attachable,omitempty"`
		EnableIPv4 *bool             `json:"enableIPv4,omitempty"`
		EnableIPv6 *bool             `json:"enableIPv6,omitempty"`
		IPAM       target.IPAM       `json:"ipam,omitzero"`
		Labels     map[string]string `json:"labels,omitempty"`
	}{
		Kind:       "network",
		Name:       network.Name,
		Hash:       "",
		Driver:     network.Driver,
		Internal:   network.Internal,
		Options:    network.Options,
		Attachable: network.Attachable,
		EnableIPv4: network.EnableIPv4,
		EnableIPv6: network.EnableIPv6,
		IPAM:       network.IPAM,
		Labels:     network.Labels,
	})
	hash := sha256.Sum256(declaration)
	return "sha256:" + hex.EncodeToString(hash[:])
}
