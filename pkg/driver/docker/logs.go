package docker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/pkg/driver"
	"github.com/sntns/nemo/pkg/errdefs"
)

// Logs follows the log of the container.
func (d *Driver) Logs(ctx context.Context, runReference driver.RunReference) (io.ReadCloser, error) {
	dockerClient, err := d.connect()
	if err != nil {
		return nil, err
	}
	foundContainer, err := findContainer(ctx, dockerClient, runReference)
	if err != nil {
		return nil, err
	}
	containerLogs, err := dockerClient.API().ContainerLogs(ctx, foundContainer.ID, client.ContainerLogsOptions{
		ShowStdout: true,
		ShowStderr: true,
		Follow:     true,
	})
	if err != nil {
		if errdefs.IsNotImplemented(err) {
			return io.NopCloser(strings.NewReader("the log of the installer is not available, because the log driver of this Docker cannot be read\n")), nil
		}
		return nil, fmt.Errorf("reading the log of the installer: %w", err)
	}

	// Without a terminal, Docker puts stdout and stderr in one stream, with a
	// header before each part.
	pipeReader, pipeWriter := io.Pipe()
	go func() {
		_, err := stdcopy.StdCopy(pipeWriter, pipeWriter, containerLogs)
		if err == nil {
			// The client may end the logs without an error once ctx has ended.
			err = ctx.Err()
		}
		pipeWriter.CloseWithError(err)
	}()
	return &installerLogReader{
		PipeReader:    pipeReader,
		containerLogs: containerLogs,
	}, nil
}

// installerLogReader reads the log of an installer. Close also closes the stream
// of Docker.
type installerLogReader struct {
	*io.PipeReader
	containerLogs io.Closer
}

func (r *installerLogReader) Close() error {
	return errors.Join(r.containerLogs.Close(), r.PipeReader.Close())
}
