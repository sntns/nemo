package engine

import (
	"context"
	"errors"
	"io"
	"slices"

	"golang.org/x/sync/errgroup"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/orchestrator"
)

// LogsOptions say which lines Logs reads.
type LogsOptions struct {
	// Events receives the events of this call. If it is nil, they go to the sink of the
	// engine.
	Events event.Sink
	orchestrator.LogOptions
}

// Logs copies the logs of the services named, or of all, each to the writer that
// openWriter gives for it. It asks for every writer before it copies a line. With Follow, it
// copies all the services at the same time. Without it, one after the other. It does not
// remove the escape sequences that the services print.
func (e *Engine) Logs(ctx context.Context, stack Stack, serviceNames []string, options LogsOptions, openWriter func(serviceName string) io.WriteCloser) (err error) {
	defer sanitizeError(&err)
	session, err := e.openSession(stack, "logs", options.Events, manifest.CallerInputs{})
	if err != nil {
		return err
	}
	defer func() { session.close(err) }()
	stackName := stack.Manifest.Name
	connection, err := session.connectTarget(ctx, stackName)
	if err != nil {
		return err
	}
	if connection.serviceReader == nil {
		return errdefs.Errorf(errdefs.ErrUnsupported, "reading logs is not supported on a %s target: use the tool of the target", connection.targetID.Kind)
	}

	if len(serviceNames) == 0 {
		services, err := connection.listServices(ctx)
		if err != nil {
			return err
		}
		for _, service := range services {
			if options.Installation != "" && service.Installation != options.Installation {
				continue
			}
			// Two installations may have a service of the same name. GetServiceLogs
			// reads both.
			if !slices.Contains(serviceNames, service.Name) {
				serviceNames = append(serviceNames, service.Name)
			}
		}
	}
	if len(serviceNames) == 0 && options.Installation != "" {
		return errdefs.Errorf(errdefs.ErrNotFound, "installation %s has no service on this target", options.Installation)
	}
	if len(serviceNames) == 0 {
		return errdefs.Errorf(errdefs.ErrNotFound, "stack %s has no service on this target", stackName)
	}

	writers := make([]io.WriteCloser, len(serviceNames))
	for i, serviceName := range serviceNames {
		writers[i] = openWriter(serviceName)
	}
	group, groupCtx := errgroup.WithContext(ctx)
	if !options.Follow {
		group.SetLimit(1)
	}
	for i, serviceName := range serviceNames {
		group.Go(func() error {
			serviceLogs, err := connection.serviceReader.GetServiceLogs(groupCtx, serviceName, options.LogOptions)
			if err != nil {
				if errdefs.IsNotFound(err) && options.Installation != "" {
					err = errdefs.Errorf(errdefs.ErrNotFound, "installation %s has no service %s", options.Installation, serviceName)
				} else if errdefs.IsNotFound(err) {
					err = errdefs.Errorf(errdefs.ErrNotFound, "stack %s has no service %s", stackName, serviceName)
				}
				return errors.Join(err, writers[i].Close())
			}
			defer serviceLogs.Close()
			_, copyError := io.Copy(writers[i], serviceLogs)
			closeError := writers[i].Close()
			return errors.Join(copyError, closeError)
		})
	}
	return group.Wait()
}
