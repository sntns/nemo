package contract

// InstallerSettingsPath is the path of the InstallerSettings in the container
// of the installer. The file is JSON.
const InstallerSettingsPath = "/cnab/app/nemo/installer-settings"

// InstallerSettings is what nemo tells gill about the target and about the run.
type InstallerSettings struct {
	// StackNetworks and StackVolumes have the names of the networks and of the
	// volumes that nemo created for the stack.
	StackNetworks []string `json:"stackNetworks,omitempty"`
	StackVolumes  []string `json:"stackVolumes,omitempty"`
	// ForceRecreate restarts every service, even if nothing changed.
	ForceRecreate bool `json:"forceRecreate,omitempty"`
}
