package engine

import (
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/records"
)

// checkRequiredTarget returns an error if the stack is not on the target of this name. Another
// machine may now have the address of this target.
func (s *stackSession) checkRequiredTarget(connection targetConnection, targetName string) error {
	if targetName == "" {
		return nil
	}
	_, err := records.FindTarget(s.manifest.Name, []records.TargetID{connection.targetID}, targetName)
	if err == nil {
		return nil
	}
	if connection.targetID.IsZero() {
		return errdefs.Errorf(errdefs.ErrPrecondition, "stack %s has no orchestrator, so it is not on %s", s.manifest.Name, targetName)
	}
	return errdefs.Errorf(errdefs.ErrPrecondition, "this address leads to %s, not to %s: nothing was changed", connection.targetID, targetName)
}
