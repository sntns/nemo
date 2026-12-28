package engine

import (
	"context"

	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/orchestrator"
)

// ListServices returns the services that the target has of the stack, or none if the target
// does not show them. It does not read the records.
func (e *Engine) ListServices(ctx context.Context, stack Stack) (_ []orchestrator.Service, err error) {
	defer sanitizeError(&err)
	session, err := e.openSession(stack, "status", event.Discard, manifest.CallerInputs{})
	if err != nil {
		return nil, err
	}
	defer func() { session.close(err) }()
	if session.orchestrator == nil {
		return nil, nil
	}
	connection, err := session.connectTarget(ctx, stack.Manifest.Name)
	if err != nil {
		return nil, err
	}
	services, err := connection.listServices(ctx)
	if err != nil {
		return nil, err
	}
	return sanitizeValue(services), nil
}
