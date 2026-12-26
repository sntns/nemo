package records

import (
	"strings"

	"github.com/sntns/nemo/next/pkg/errdefs"
)

// FindTarget returns the target that has this name, of the targets of a stack. The
// name is "swarm k2x9", "swarm:k2x9", or its first characters if no other target
// starts with them.
func FindTarget(stackName string, targetIDs []TargetID, name string) (TargetID, error) {
	comparedName := strings.Replace(name, " ", ":", 1)

	matchingTargetIDs := []TargetID{}
	targetNames := []string{}
	for _, targetID := range targetIDs {
		fullName := targetID.Kind + ":" + targetID.ID
		if fullName == comparedName {
			return targetID, nil
		}
		if targetID.IsZero() {
			continue
		}
		targetNames = append(targetNames, targetID.String())
		if strings.HasPrefix(fullName, comparedName) {
			matchingTargetIDs = append(matchingTargetIDs, targetID)
		}
	}
	if len(targetNames) == 0 {
		return TargetID{}, errdefs.Errorf(errdefs.ErrNotFound, "stack %s has no target named %s, because it is on no target", stackName, name)
	}
	if len(matchingTargetIDs) == 0 {
		return TargetID{}, errdefs.Errorf(errdefs.ErrNotFound, "stack %s has no target named %s: its targets are %s", stackName, name, strings.Join(targetNames, " and "))
	}
	if len(matchingTargetIDs) > 1 {
		return TargetID{}, errdefs.Errorf(errdefs.ErrNotFound, "%s is the start of the names of %d targets of stack %s: its targets are %s", name, len(matchingTargetIDs), stackName, strings.Join(targetNames, " and "))
	}
	return matchingTargetIDs[0], nil
}
