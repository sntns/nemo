package kubernetes

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// logGracePeriod is the time that the last lines of a log may take to arrive
// after the end of the container.
const logGracePeriod = 3 * time.Second

// errLogIdle means that the container has ended, but that the end of its log
// does not arrive.
var errLogIdle = fmt.Errorf("the node opened the log but sent nothing for %s", logGracePeriod)

// logStream is the log of the installer, opened once. It may end before the
// installer does.
type logStream struct {
	content io.ReadCloser
	lines   *bufio.Reader
	// ctx is the context that the log was opened with. Its cause says why the
	// stream was closed before its end.
	ctx    context.Context
	cancel context.CancelCauseFunc
	// idleTimer closes the stream if no line comes. It is nil while the installer
	// runs, because a running installer may print nothing for hours.
	idleTimer *time.Timer
}

// openLogToFollow opens the log of an installer that runs. The stream has the lines
// that the installer prints from now on too.
func (d *Driver) openLogToFollow(ctx context.Context, kubernetesClient kubernetes.Interface, podName string, sinceTime *metav1.Time) (*logStream, error) {
	streamContext, cancelStream := context.WithCancelCause(ctx)
	go func() {
		// A node may leave the log open after the end of the installer. Close it.
		// It is an exception, so ask for the pod less often than elsewhere.
		defer cancelStream(nil)
		_, err := d.waitForInstallerExit(streamContext, kubernetesClient, podName, 5*d.pollInterval)
		if err != nil {
			return
		}
		select {
		case <-streamContext.Done():
		case <-time.After(logGracePeriod):
		}
	}()

	content, err := d.podLogOpener(streamContext, d.settings.Namespace, podName, &corev1.PodLogOptions{
		Container:  installerContainerName,
		Follow:     true,
		Timestamps: true,
		SinceTime:  sinceTime,
	})
	if err != nil {
		cause := context.Cause(streamContext)
		cancelStream(nil)
		if cause != nil {
			return nil, cause
		}
		return nil, err
	}
	return &logStream{
		content: content,
		lines:   bufio.NewReader(content),
		ctx:     streamContext,
		cancel:  cancelStream,
	}, nil
}

// openLogToEnd opens the log of an installer that has ended. The stream ends after
// the last line, or with errLogIdle.
func (d *Driver) openLogToEnd(ctx context.Context, podName string, sinceTime *metav1.Time) (*logStream, error) {
	streamContext, cancelStream := context.WithCancelCause(ctx)
	idleTimer := time.AfterFunc(logGracePeriod, func() { cancelStream(errLogIdle) })

	content, err := d.podLogOpener(streamContext, d.settings.Namespace, podName, &corev1.PodLogOptions{
		Container:  installerContainerName,
		Timestamps: true,
		SinceTime:  sinceTime,
	})
	if err != nil {
		cause := context.Cause(streamContext)
		idleTimer.Stop()
		cancelStream(nil)
		if cause != nil {
			return nil, cause
		}
		return nil, err
	}
	return &logStream{
		content:   content,
		lines:     bufio.NewReader(content),
		ctx:       streamContext,
		cancel:    cancelStream,
		idleTimer: idleTimer,
	}, nil
}

// readLine returns the next line with its line break. At the end of the stream, it
// returns io.EOF, and the text that has no line break if there is one.
func (s *logStream) readLine() (string, error) {
	if s.idleTimer != nil {
		s.idleTimer.Reset(logGracePeriod)
	}
	line, err := s.lines.ReadString('\n')
	if s.idleTimer != nil {
		s.idleTimer.Stop()
	}
	if err != nil {
		if errors.Is(err, io.EOF) {
			return line, io.EOF
		}
		cause := context.Cause(s.ctx)
		if cause != nil {
			return "", cause
		}
		return "", err
	}
	return line, nil
}

func (s *logStream) close() {
	s.content.Close()
	if s.idleTimer != nil {
		s.idleTimer.Stop()
	}
	s.cancel(nil)
}
