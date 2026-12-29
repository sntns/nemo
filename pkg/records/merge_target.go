package records

import (
	"encoding/json"
	"maps"
	"reflect"
	"slices"

	"github.com/sntns/nemo/pkg/target"
)

// MergeTarget adds the records that SplitTarget returned for a target. If
// targetID is empty, they are those of a whole stack, with its other targets.
// hasChange is true if there was something to add. isMerged is false if the
// stack already has different records of one of these targets or of one of their
// installations. Nothing is added then.
func (s *StackRecords) MergeTarget(targetStack *StackRecords, targetID TargetID) (hasChange, isMerged bool) {
	// The target of the installations of a whole stack is not saved.
	for _, installation := range targetStack.Installations {
		if targetID.IsZero() {
			targetID = installation.TargetID()
		}
	}

	// Each target is merged in its turn. targetID is the last one, so it is the
	// selected target at the end. If it is empty, the installations that are on no
	// target are merged with each other target.
	mergedTargetIDs := []TargetID{}
	for _, targetName := range slices.Sorted(maps.Keys(targetStack.OtherTargets)) {
		mergedTargetIDs = append(mergedTargetIDs, target.ParseIdentity(targetName))
	}
	if !targetID.IsZero() || len(mergedTargetIDs) == 0 {
		mergedTargetIDs = append(mergedTargetIDs, targetID)
	}

	mergedStack := s.Clone()
	for _, mergedTargetID := range mergedTargetIDs {
		addedStack, _ := targetStack.SplitTarget(mergedTargetID)
		if addedStack == nil {
			continue
		}
		mergedStack.SelectTarget(mergedTargetID)

		for installationName, installation := range addedStack.Installations {
			existingInstallation := mergedStack.Installations[installationName]
			if existingInstallation == nil {
				hasChange = true
				continue
			}
			if !reflect.DeepEqual(existingInstallation, installation) {
				return false, false
			}
		}
		for installationName, existingInstallation := range mergedStack.Installations {
			if existingInstallation.TargetID() == mergedTargetID && addedStack.Installations[installationName] == nil {
				return false, false
			}
		}

		if mergedStack.Installations == nil {
			mergedStack.Installations = map[string]*Installation{}
		}
		maps.Copy(mergedStack.Installations, addedStack.Installations)
		if mergedStack.Bundles == nil {
			mergedStack.Bundles = map[string]json.RawMessage{}
		}
		maps.Copy(mergedStack.Bundles, addedStack.Bundles)
		if mergedStack.Addresses == nil && len(addedStack.Addresses) > 0 {
			mergedStack.Addresses = map[string]target.Address{}
		}
		maps.Copy(mergedStack.Addresses, addedStack.Addresses)
		mergedStack.LastOperation = addedStack.LastOperation
		mergedStack.Serial = max(mergedStack.Serial, addedStack.Serial)
	}
	*s = *mergedStack
	return hasChange, true
}
