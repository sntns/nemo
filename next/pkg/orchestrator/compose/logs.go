package compose

import (
	"context"
	"fmt"
	"io"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
	"golang.org/x/sync/errgroup"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/orchestrator"
)

// GetServiceLogs reads the logs of all the containers of a service. It reads them
// at the same time if they are followed, and one after the other if not.
func (compose *Orchestrator) GetServiceLogs(ctx context.Context, serviceName string, options orchestrator.LogOptions) (io.ReadCloser, error) {
	serviceFilter := compose.stackLabelFilter().Add("label", labels.Service+"="+serviceName)
	if options.Installation != "" {
		serviceFilter = serviceFilter.Add("label", labels.Installation+"="+options.Installation)
	}
	containers, err := compose.listContainers(ctx, serviceFilter)
	if err != nil {
		return nil, err
	}
	if len(containers) == 0 {
		return nil, errdefs.Errorf(errdefs.ErrNotFound, "stack %s has no service %s", compose.stackName, serviceName)
	}

	logContext, cancel := context.WithCancel(ctx)
	reader, writer := io.Pipe()
	go func() {
		copies, copyContext := errgroup.WithContext(logContext)
		if !options.Follow {
			copies.SetLimit(1)
		}
		for _, summary := range containers {
			copies.Go(func() error {
				return compose.copyContainerLogs(copyContext, writer, summary, options)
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

func (compose *Orchestrator) copyContainerLogs(ctx context.Context, output io.Writer, summary container.Summary, options orchestrator.LogOptions) error {
	dockerClient, err := compose.connect()
	if err != nil {
		return err
	}
	inspectedContainer, err := dockerClient.ContainerInspect(ctx, summary.ID)
	if err != nil {
		return err
	}
	logs, err := dockerClient.API().ContainerLogs(ctx, summary.ID, client.ContainerLogsOptions{
		ShowStdout: true,
		ShowStderr: true,
		Follow:     options.Follow,
		Tail:       options.Tail,
	})
	if err != nil {
		return fmt.Errorf("reading the logs of %s: %w", getContainerName(summary), err)
	}
	defer logs.Close()

	// Without a terminal, Docker puts stdout and stderr in one stream, with a
	// header before each part.
	if inspectedContainer.Config.Tty {
		_, err = io.Copy(output, logs)
	} else {
		_, err = stdcopy.StdCopy(output, output, logs)
	}
	return err
}
