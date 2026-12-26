package runner

import (
	"context"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/event"
)

// ReadResult reads the result of a run that ended after its nemo was killed. What the
// installer printed is not emitted: the killed command had shown it.
func (r Runner) ReadResult(ctx context.Context, runReference driver.RunReference, outputPaths map[string]string, isBuiltByNemo bool) (Result, error) {
	output := &installerOutput{
		events:        event.Discard,
		runID:         runReference.RunID,
		isBuiltByNemo: isBuiltByNemo,
	}
	return r.waitForResult(ctx, runReference, outputPaths, output)
}
