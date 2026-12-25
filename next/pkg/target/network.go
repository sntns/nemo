package target

// Network is a network that the installations of a stack share. nemo creates
// it, and not an installer.
type Network struct {
	Name string
	// Hash is the hash of the declaration. If it is different, nemo must change
	// the network.
	Hash     string
	Driver   string
	Internal bool
	Options  map[string]string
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
	// the hash, and the driver and the options if the target knows them.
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
