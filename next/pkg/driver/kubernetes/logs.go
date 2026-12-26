package kubernetes

import (
	"context"
	"errors"
	"io"
	"strings"

	"github.com/sntns/nemo/next/pkg/contract"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/event"
)

// Logs follows the log of the installer, without the sealed outputs. The log is
// empty if the pod is gone, or if the installer never started.
func (d *Driver) Logs(ctx context.Context, runReference driver.RunReference) (io.ReadCloser, error) {
	kubernetesClient, err := d.connect()
	if err != nil {
		return nil, err
	}
	job, err := d.findJob(ctx, kubernetesClient, runReference)
	if err != nil {
		return nil, err
	}
	// Discard the events: Wait already emits the reason why the pod is pending.
	pod, err := d.waitForPod(ctx, kubernetesClient, job, runReference, event.Discard)
	if err != nil {
		var notStarted *notStartedError
		if errors.As(err, &notStarted) || errors.Is(err, errPodGone) {
			return io.NopCloser(strings.NewReader("")), nil
		}
		return nil, err
	}

	followContext, cancelFollowing := context.WithCancel(ctx)
	follower := d.newLogFollower(kubernetesClient, pod.Name)
	pipeReader, pipeWriter := io.Pipe()
	go func() {
		defer follower.Close()
		for {
			line, isEnd, err := follower.ReadLine(followContext)
			if err != nil {
				pipeWriter.CloseWithError(err)
				return
			}
			if isEnd {
				pipeWriter.CloseWithError(io.EOF)
				return
			}
			if contract.IsSealedOutput(line) {
				continue
			}
			if _, err := io.WriteString(pipeWriter, line); err != nil {
				// The caller closed its reader.
				return
			}
		}
	}()
	return &installerLogReader{
		PipeReader:      pipeReader,
		cancelFollowing: cancelFollowing,
	}, nil
}

// installerLogReader reads the log of an installer. Close also stops the
// follower.
type installerLogReader struct {
	*io.PipeReader
	cancelFollowing context.CancelFunc
}

func (r *installerLogReader) Close() error {
	r.cancelFollowing()
	return r.PipeReader.Close()
}
