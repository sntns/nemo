package swarm

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"slices"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/client"
	"golang.org/x/sync/errgroup"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/orchestrator"
)

// GetServiceLogs reads the logs of all the tasks of a service, on every node. Two
// installations of the stack may each have a service of this name: it reads both, unless
// the options name one.
// It reads them at the same time if they are followed, and one after the other if
// not.
func (cluster *Orchestrator) GetServiceLogs(ctx context.Context, serviceName string, options orchestrator.LogOptions) (io.ReadCloser, error) {
	serviceFilter := cluster.stackLabelFilter().Add("label", labels.Service+"="+serviceName)
	if options.Installation != "" {
		serviceFilter = serviceFilter.Add("label", labels.Installation+"="+options.Installation)
	}
	foundServices, err := cluster.listSwarmServices(ctx, serviceFilter)
	if err != nil {
		return nil, err
	}
	if len(foundServices) == 0 {
		return nil, errdefs.Errorf(errdefs.ErrNotFound, "stack %s has no service %s", cluster.stackName, serviceName)
	}

	slices.SortFunc(foundServices, func(a, b swarm.Service) int {
		return cmp.Compare(a.Spec.Labels[labels.Installation], b.Spec.Labels[labels.Installation])
	})

	logContext, cancel := context.WithCancel(ctx)
	reader, writer := io.Pipe()
	go func() {
		copies, copyContext := errgroup.WithContext(logContext)
		if !options.Follow {
			copies.SetLimit(1)
		}
		for _, service := range foundServices {
			copies.Go(func() error {
				containerSpec := service.Spec.TaskTemplate.ContainerSpec
				hasTerminal := containerSpec != nil && containerSpec.TTY
				return cluster.copyServiceLogs(copyContext, writer, service.ID, service.Spec.Name, hasTerminal, options)
			})
		}
		writer.CloseWithError(copies.Wait())
	}()
	return &serviceLogReader{PipeReader: reader, cancel: cancel}, nil
}

// serviceLogReader stops the copy of the logs when it is closed.
type serviceLogReader struct {
	*io.PipeReader
	cancel context.CancelFunc
}

func (logs *serviceLogReader) Close() error {
	logs.cancel()
	return logs.PipeReader.Close()
}

func (cluster *Orchestrator) copyServiceLogs(ctx context.Context, output io.Writer, serviceID, serviceName string, hasTerminal bool, options orchestrator.LogOptions) error {
	dockerClient, err := cluster.connect()
	if err != nil {
		return err
	}
	logs, err := dockerClient.API().ServiceLogs(ctx, serviceID, client.ServiceLogsOptions{
		ShowStdout: true,
		ShowStderr: true,
		Follow:     options.Follow,
		Tail:       options.Tail,
	})
	if err != nil {
		return fmt.Errorf("reading the logs of %s: %w", serviceName, err)
	}
	defer logs.Close()

	// Without a terminal, Docker puts stdout and stderr in one stream, with a
	// header before each part.
	if hasTerminal {
		_, err = io.Copy(output, logs)
	} else {
		_, err = stdcopy.StdCopy(output, output, logs)
	}
	return err
}
