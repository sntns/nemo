package records

import (
	"maps"
	"slices"
)

// Clone returns a copy that can be changed while others read the original.
func (s *StackRecords) Clone() *StackRecords {
	if s == nil {
		return nil
	}
	clone := *s
	clone.Bundles = maps.Clone(s.Bundles)
	clone.Addresses = maps.Clone(s.Addresses)
	clone.Installations = cloneInstallations(s.Installations)
	clone.OtherTargets = nil
	if len(s.OtherTargets) > 0 {
		clone.OtherTargets = map[string]*TargetRecords{}
	}
	for targetName, otherTarget := range s.OtherTargets {
		clone.OtherTargets[targetName] = &TargetRecords{
			Installations: cloneInstallations(otherTarget.Installations),
			LastOperation: otherTarget.LastOperation,
		}
	}
	return &clone
}

// cloneInstallations never returns nil, because the caller adds installations
// to the clone.
func cloneInstallations(installations map[string]*Installation) map[string]*Installation {
	clones := make(map[string]*Installation, len(installations))
	for installationName, installation := range installations {
		clone := *installation
		clone.Bundle.Images = maps.Clone(installation.Bundle.Images)
		clone.Bundle.ImageSources = maps.Clone(installation.Bundle.ImageSources)
		clone.PreviousImages = maps.Clone(installation.PreviousImages)
		clone.Inputs.Parameters = maps.Clone(installation.Inputs.Parameters)
		clone.Inputs.Credentials = maps.Clone(installation.Inputs.Credentials)
		clone.Inputs.ObjectIDs = maps.Clone(installation.Inputs.ObjectIDs)
		clone.Dependencies = maps.Clone(installation.Dependencies)
		clone.Outputs = maps.Clone(installation.Outputs)
		clone.Runs = slices.Clone(installation.Runs)
		if installation.PendingRun != nil {
			pendingRun := *installation.PendingRun
			pendingRun.Bundle.Images = maps.Clone(installation.PendingRun.Bundle.Images)
			pendingRun.Bundle.ImageSources = maps.Clone(installation.PendingRun.Bundle.ImageSources)
			pendingRun.Inputs.Parameters = maps.Clone(installation.PendingRun.Inputs.Parameters)
			pendingRun.Inputs.Credentials = maps.Clone(installation.PendingRun.Inputs.Credentials)
			pendingRun.Inputs.ObjectIDs = maps.Clone(installation.PendingRun.Inputs.ObjectIDs)
			pendingRun.Dependencies = maps.Clone(installation.PendingRun.Dependencies)
			clone.PendingRun = &pendingRun
		}
		clones[installationName] = &clone
	}
	return clones
}
