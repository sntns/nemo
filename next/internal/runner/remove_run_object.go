package runner

import (
	"context"
	"fmt"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/event"
)

// RemoveRunObject removes the run object of a run whose end is recorded, even if ctx
// is canceled. A failure is a warning: the next command removes the run object.
func (r Runner) RemoveRunObject(ctx context.Context, runReference driver.RunReference) {
	err := r.Driver.Remove(context.WithoutCancel(ctx), runReference)
	if err != nil {
		r.Events.Emit(event.Event{
			Kind:  event.Warning,
			RunID: runReference.RunID,
			Text:  fmt.Sprintf("the installer of %s ended but could not be removed from the target, the next command will try again: %v", runReference.Installation, err),
		})
	}
}
