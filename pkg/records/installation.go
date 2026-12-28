package records

import "maps"

// Installation is a bundle installed under a name, with its runs.
type Installation struct {
	// LastAppliedRun is the last install, upgrade or uninstall whose installer
	// started. What is on the target comes from this run. Its action is empty
	// if there was no such run. Its target is empty if the bundle leaves
	// nothing on a target.
	LastAppliedRun Run `json:"lastAppliedRun,omitzero"`
	// Installed is true after a successful install or upgrade, and false after
	// a successful uninstall.
	Installed bool `json:"installed"`
	// Bundle is the bundle of LastAppliedRun, at its current address.
	Bundle BundleRef `json:"bundle,omitzero"`
	// PreviousImages has the images that LastAppliedRun deployed, if the bundle
	// was relocated after that run. The target still runs these.
	PreviousImages map[string]string `json:"previousImages,omitempty"`
	// Inputs has the inputs of the last install or upgrade.
	Inputs Inputs `json:"inputs,omitzero"`
	// Dependencies has the installations that the last install or upgrade
	// depended on, by their alias in the bundle. The uninstall needs them too.
	Dependencies map[string]string `json:"dependencies,omitempty"`
	Outputs      map[string]Output `json:"outputs,omitempty"`
	// PendingRun is a run whose end is not recorded. It is still running, or
	// its nemo was killed.
	PendingRun *PendingRun `json:"pendingRun,omitempty"`
	// Runs are the last finished runs, the oldest first.
	Runs []Run `json:"runs,omitempty"`
}

// BundleRef identifies the bundle of a run.
type BundleRef struct {
	Address    string `json:"address"`
	Repository string `json:"repository,omitempty"`
	Version    string `json:"version,omitempty"`
	Digest     string `json:"digest"`
	// ContractVersion is the version of the contract with gill, for a bundle that
	// nemo built.
	ContractVersion int `json:"contractVersion,omitempty"`
	// HasStatusAction is true if the bundle has the action io.cnab.status.
	HasStatusAction bool `json:"hasStatusAction,omitempty"`
	// Images has the relocated images, written name@digest, by their name in
	// the bundle.json. It is the relocation map of CNAB.
	Images map[string]string `json:"images,omitempty"`
	// ImageSources has the images that nemo loads into the target, because the
	// target may not reach their registry. The value is the address that nemo
	// read the image from.
	ImageSources map[string]string `json:"imageSources,omitempty"`
}

// LastRun returns the pending run, or else the last finished run.
func (i *Installation) LastRun() Run {
	if i.PendingRun != nil {
		return i.PendingRun.ToRun(Running)
	}
	if len(i.Runs) > 0 {
		return i.Runs[len(i.Runs)-1]
	}
	return Run{}
}

// IsPresent reports whether the target may have something of the installation.
// An installation that is not present is only in the records for its history.
func (i *Installation) IsPresent() bool {
	if i == nil || i.LastAppliedRun.Action == "" {
		return false
	}
	isUninstalled := i.LastAppliedRun.Action == ActionUninstall && i.LastAppliedRun.Status == Succeeded
	return !isUninstalled
}

// TargetID returns the target of the installation: the one that it is on, that
// it is being installed on, or that it was last on. It is empty for a bundle
// that leaves nothing on a target, for example one that creates a bucket in a
// cloud.
func (i *Installation) TargetID() TargetID {
	if i.PendingRun != nil {
		if i.PendingRun.LeavesNothingOnTarget {
			return TargetID{}
		}
		return i.PendingRun.Target
	}
	if i.LastAppliedRun.Action != "" {
		return i.LastAppliedRun.Target
	}
	if len(i.Runs) > 0 {
		return i.Runs[len(i.Runs)-1].Target
	}
	return TargetID{}
}

// DeployedImages returns the images that the last applied run deployed.
func (i *Installation) DeployedImages() map[string]string {
	if i.PreviousImages != nil {
		return i.PreviousImages
	}
	return i.Bundle.Images
}

// RelocateBundle records the new address of the bundle. Nothing changes on the
// target.
func (i *Installation) RelocateBundle(relocatedBundle BundleRef) {
	deployedImages := i.DeployedImages()
	i.Bundle = relocatedBundle
	i.PreviousImages = deployedImages
	if maps.Equal(deployedImages, relocatedBundle.Images) {
		i.PreviousImages = nil
	}
}
