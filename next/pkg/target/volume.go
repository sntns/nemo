package target

// Volume is a volume that the installations of a stack share. nemo creates it,
// and not an installer.
type Volume struct {
	Name string
	// Hash is the hash of the declaration. If it is different, the plan refuses
	// the volume, because it would lose its data if nemo created it again.
	Hash    string
	Driver  string
	Options map[string]string
	// Labels are not in the hash, because Docker cannot change those of a volume.
	Labels map[string]string
}

// VolumeInspection is what the target has under the name of a volume.
type VolumeInspection struct {
	Exists bool
	// OwnedByStack is true if the volume has the label of the stack. If it is
	// false, the volume belongs to another stack, or nemo does not manage it.
	OwnedByStack bool
	// ID is the ID on the target. It is only set for a volume of the stack.
	ID string
	// Volume describes a volume of the stack as it is on the target. It has the
	// hash, and the driver, the options and the labels if the target knows them.
	Volume Volume
	// UnsupportedError tells why the orchestrator cannot create the volume as
	// it is declared. For example, Podman ignores some options. The plan then
	// refuses the volume.
	UnsupportedError error
}

// VolumeSummary is a volume that has the label of a stack.
type VolumeSummary struct {
	Name string
	// Installation is the installation whose installer created the volume. It
	// is empty for a volume that nemo created.
	Installation string
}
