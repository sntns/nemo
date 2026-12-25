package records

import "time"

// RunStatus is the status of a run, or of an operation.
type RunStatus string

const (
	Running   RunStatus = "running"
	Succeeded RunStatus = "succeeded"
	Failed    RunStatus = "failed"
	Canceled  RunStatus = "canceled"
)

const (
	ActionInstall   = "install"
	ActionUpgrade   = "upgrade"
	ActionUninstall = "uninstall"
)

// Run is one run of an installer.
type Run struct {
	ID      string    `json:"id"`
	Action  string    `json:"action"`
	Version string    `json:"version,omitempty"`
	Digest  string    `json:"digest,omitempty"`
	Target  TargetID  `json:"target,omitzero"`
	Status  RunStatus `json:"status"`
	Created time.Time `json:"created,omitzero"`
	Ended   time.Time `json:"ended,omitzero"`
	Message string    `json:"message,omitempty"`
}

// PendingRun is a run whose end is not recorded. nemo writes it before the
// installer starts. If nemo is killed, the next nemo has everything that it
// needs to record the end of the run.
type PendingRun struct {
	ID           string            `json:"id"`
	Action       string            `json:"action"`
	Bundle       BundleRef         `json:"bundle"`
	Inputs       Inputs            `json:"inputs,omitzero"`
	Dependencies map[string]string `json:"dependencies,omitempty"`
	Target       TargetID          `json:"target"`
	Created      time.Time         `json:"created"`
	// LeavesNothingOnTarget is true if Target only runs the installer, and if
	// the bundle creates its objects somewhere else.
	LeavesNothingOnTarget bool `json:"leavesNothingOnTarget,omitempty"`
	// InstallerStarted is true once the target has the run object. If the run
	// object is not found later, it tells whether the end of the run is lost,
	// or whether the installer never ran.
	InstallerStarted bool `json:"installerStarted,omitempty"`
}

// ToRun returns the run with its status.
func (p PendingRun) ToRun(status RunStatus) Run {
	return Run{
		ID:      p.ID,
		Action:  p.Action,
		Version: p.Bundle.Version,
		Digest:  p.Bundle.Digest,
		Target:  p.Target,
		Status:  status,
		Created: p.Created,
	}
}

// IsInstallOrUpgrade reports whether an action is an install or an upgrade.
// These two actions apply the inputs of an installation.
func IsInstallOrUpgrade(action string) bool {
	return action == ActionInstall || action == ActionUpgrade
}

// IsBuiltInAction reports whether CNAB defines the action: install, upgrade or
// uninstall. Only these actions change what is installed. The custom actions of
// a bundle do not.
func IsBuiltInAction(action string) bool {
	return action == ActionInstall || action == ActionUpgrade || action == ActionUninstall
}
