package target

import (
	"maps"
	"net/netip"
	"slices"
)

// Network is a network that the installations of a stack share. nemo creates
// it, and not an installer.
type Network struct {
	Name string
	// Hash is the hash of the declaration. If it is different, nemo must change
	// the network.
	Hash       string
	Driver     string
	Internal   bool
	Attachable bool
	// EnableIPv4 and EnableIPv6 are nil if the declaration does not set them:
	// Docker chooses.
	EnableIPv4 *bool
	EnableIPv6 *bool
	IPAM       IPAM
	Options    map[string]string
	Labels     map[string]string
}

// IPAM is how the addresses of a network are chosen. It is empty if the
// declaration leaves that to Docker.
type IPAM struct {
	Driver  string            `json:"driver,omitempty"`
	Options map[string]string `json:"options,omitempty"`
	Pools   []IPAMPool        `json:"pools,omitempty"`
}

// IPAMPool is a subnet of a network. Its fields are zero if the declaration does
// not set them.
type IPAMPool struct {
	Subnet  netip.Prefix `json:"subnet,omitzero"`
	IPRange netip.Prefix `json:"ipRange,omitzero"`
	Gateway netip.Addr   `json:"gateway,omitzero"`
	// AuxiliaryAddresses are addresses that Docker gives to no container, by the
	// name of what has them.
	AuxiliaryAddresses map[string]netip.Addr `json:"auxiliaryAddresses,omitempty"`
}

// Equal returns true if both choose the addresses in the same way.
func (ipam IPAM) Equal(otherIPAM IPAM) bool {
	return ipam.Driver == otherIPAM.Driver &&
		maps.Equal(ipam.Options, otherIPAM.Options) &&
		slices.EqualFunc(ipam.Pools, otherIPAM.Pools, IPAMPool.Equal)
}

// Equal returns true if both have the same addresses.
func (pool IPAMPool) Equal(otherPool IPAMPool) bool {
	return pool.Subnet == otherPool.Subnet &&
		pool.IPRange == otherPool.IPRange &&
		pool.Gateway == otherPool.Gateway &&
		maps.Equal(pool.AuxiliaryAddresses, otherPool.AuxiliaryAddresses)
}

// NetworkInspection is what the target has under the name of a network.
type NetworkInspection struct {
	Exists bool
	// OwnedByStack is true if the network has the label of the stack. If it is
	// false, the network belongs to another stack, or nemo does not manage it.
	OwnedByStack bool
	// ID is the ID on the target. It is only set for a network of the stack. It
	// changes when the network is created again.
	ID string
	// Network describes a network of the stack as it is on the target. It has
	// the hash, and the settings if the target knows them. It does not have those
	// that Docker chose because the declaration does not set them.
	Network Network
	// Attachments has what uses the network.
	Attachments []Attachment
	// UnsupportedError tells why the orchestrator cannot create the network as
	// it is declared. For example, Podman ignores some options. The plan then
	// refuses the network.
	UnsupportedError error
}

// NetworkSummary is a network that has the label of a stack.
type NetworkSummary struct {
	Name string
	// Installation is the installation whose installer created the network. It
	// is empty for a network that nemo created.
	Installation string
}

// Attachment is what uses a network: a service of a stack, or a container that
// nemo does not manage. A stopped container counts too, because it cannot start
// again if the network is created again.
type Attachment struct {
	// Stack is empty for a container that nemo does not manage.
	Stack        string
	Installation string
	Service      string
}
