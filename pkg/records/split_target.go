package records

import "github.com/sntns/nemo/pkg/target"

// SplitTarget returns two copies. targetStack has the records of the target, and
// the installations that are on no target. remainingStack has the records of the
// other targets.
//
// remainingStack is nil if there is no other target. targetStack is nil if only
// other targets have the stack, because the installations that are on no target
// then belong to them. If targetID is empty, targetStack is the whole stack.
func (s *StackRecords) SplitTarget(targetID TargetID) (targetStack, remainingStack *StackRecords) {
	targetStack = s.Clone()
	if s == nil || targetID.IsZero() {
		return targetStack, nil
	}
	targetStack.SelectTarget(targetID)
	if len(targetStack.OtherTargets) == 0 {
		return targetStack, nil
	}

	isOnTarget := false
	for _, installation := range targetStack.Installations {
		if installation.TargetID() == targetID {
			isOnTarget = true
		}
	}
	remainingStack = s.Clone()
	if !isOnTarget {
		return nil, remainingStack
	}

	targetStack.OtherTargets = nil
	targetStack.Addresses = nil
	address, hasAddress := s.Addresses[targetID.String()]
	if hasAddress {
		targetStack.Addresses = map[string]target.Address{targetID.String(): address}
	}
	delete(remainingStack.Addresses, targetID.String())
	remainingStack.SelectTarget(targetID)
	remainingStack.Installations = map[string]*Installation{}
	remainingStack.LastOperation = Operation{}
	return targetStack, remainingStack
}
