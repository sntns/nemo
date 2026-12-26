package engine

import (
	"context"

	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/records"
)

// GetTarget connects to the target of a manifest and returns its identity. It is empty
// for a manifest that names no orchestrator.
func (e *Engine) GetTarget(ctx context.Context, stack Stack) (_ records.TargetID, err error) {
	defer sanitizeError(&err)
	session, err := e.openSession(stack, "status", event.Discard, manifest.CallerInputs{})
	if err != nil {
		return records.TargetID{}, err
	}
	defer func() { session.close(err) }()
	if session.orchestrator == nil {
		return records.TargetID{}, nil
	}
	connection, err := session.connectTarget(ctx, stack.Manifest.Name)
	if err != nil {
		return records.TargetID{}, err
	}
	return connection.targetID, nil
}
