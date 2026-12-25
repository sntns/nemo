package records

import (
	"strings"

	"github.com/sntns/nemo/next/pkg/errdefs"
)

// FindTarget returns the target of the stack that has this name. The name is
// "swarm k2x9", "swarm:k2x9", or its first characters if no other target starts
// with them.
func (s *StackRecords) FindTarget(name string) (TargetID, error) {
	comparedName := strings.Replace(name, " ", ":", 1)

	matchingTargetIDs := []TargetID{}
	targetNames := []string{}
	for _, targetID := range s.ListTargets() {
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
		return TargetID{}, errdefs.Errorf(errdefs.ErrNotFound, "stack %s has no target named %s, because it is on no target", s.Name, name)
	}
	if len(matchingTargetIDs) == 0 {
		return TargetID{}, errdefs.Errorf(errdefs.ErrNotFound, "stack %s has no target named %s: its targets are %s", s.Name, name, strings.Join(targetNames, " and "))
	}
	if len(matchingTargetIDs) > 1 {
		return TargetID{}, errdefs.Errorf(errdefs.ErrNotFound, "%s is the start of the names of %d targets of stack %s: its targets are %s", name, len(matchingTargetIDs), s.Name, strings.Join(targetNames, " and "))
	}
	return matchingTargetIDs[0], nil
}
