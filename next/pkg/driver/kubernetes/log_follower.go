package kubernetes

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// errStreamEnded means that the open stream ended while the installer runs.
var errStreamEnded = errors.New("the cluster closed the log")

// logFollower reads the log of an installer line by line, from the first one to
// the end of the installer.
//
// A cluster may close the log too early, for example when a connection is idle
// or when a node restarts. It may also leave the log open after the end of the
// installer. So the follower opens the log again after the last line that it
// read, as often as needed, and once more after the end of the installer.
type logFollower struct {
	driver           *Driver
	kubernetesClient kubernetes.Interface
	podName          string

	// installerEndedAt is when the follower saw that the installer had ended. It is
	// zero while the installer runs.
	installerEndedAt time.Time
	// checkedAt is when the follower last asked the cluster for the pod.
	checkedAt time.Time
	// stream is the open log, or nil.
	stream   *logStream
	position logPosition
}

func (d *Driver) newLogFollower(kubernetesClient kubernetes.Interface, podName string) *logFollower {
	return &logFollower{
		driver:           d,
		kubernetesClient: kubernetesClient,
		podName:          podName,
	}
}

// ReadLine returns the next line that the installer printed. After the last one,
// isEnd is true and there is no line.
func (f *logFollower) ReadLine(ctx context.Context) (line string, isEnd bool, err error) {
	for {
		if f.stream == nil {
			hasLog, err := f.checkPod(ctx)
			if err != nil {
				return "", false, err
			}
			if !hasLog {
				return "", true, nil
			}

			sinceTime := f.position.prepareOpening()
			if f.installerEndedAt.IsZero() {
				f.stream, err = f.driver.openLogToFollow(ctx, f.kubernetesClient, f.podName, sinceTime)
			} else {
				f.stream, err = f.driver.openLogToEnd(ctx, f.podName, sinceTime)
			}
			if err != nil {
				if f.mustGiveUp(err) {
					return "", false, err
				}
				// Open the log again.
				continue
			}
		}

		line, isEnd, err := f.readNewLine()
		if err != nil {
			f.Close()
			if f.mustGiveUp(err) {
				return "", false, err
			}
			// Open the log again, after the last line read.
			continue
		}
		return line, isEnd, nil
	}
}

// Close closes the open log, if there is one.
func (f *logFollower) Close() {
	if f.stream == nil {
		return
	}
	f.stream.close()
	f.stream = nil
}

// checkPod asks the cluster whether the installer has ended, before its log is
// opened. It returns false if there is no log: the pod is gone, or its installer
// never ran.
func (f *logFollower) checkPod(ctx context.Context) (hasLog bool, err error) {
	// A node may close a log as soon as it opens it, so wait for the interval
	// between two tries.
	select {
	case <-ctx.Done():
	case <-time.After(time.Until(f.checkedAt.Add(f.driver.pollInterval))):
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	f.checkedAt = time.Now()

	err = pollCluster(ctx, f.driver.pollInterval, func() (bool, error) {
		pod, err := f.kubernetesClient.CoreV1().Pods(f.driver.settings.Namespace).Get(ctx, f.podName, metav1.GetOptions{})
		if err != nil {
			if apierrors.IsNotFound(err) {
				return true, nil
			}
			return false, err
		}

		_, hasEnded := getInstallerExit(*pod)
		if !hasEnded {
			hasLog = true
			return true, nil
		}
		if f.installerEndedAt.IsZero() {
			f.installerEndedAt = time.Now()
		}
		hasLog = slices.ContainsFunc(pod.Status.ContainerStatuses, func(containerStatus corev1.ContainerStatus) bool {
			return containerStatus.Name == installerContainerName && containerStatus.State.Terminated != nil
		})
		return true, nil
	})
	return hasLog, err
}

// readNewLine returns the next line of the open stream that was not read before.
// isEnd is true at the end of a stream that was opened after the end of the
// installer: it had all the lines.
func (f *logFollower) readNewLine() (line string, isEnd bool, err error) {
	for {
		timestampedLine, err := f.stream.readLine()
		if err != nil {
			if err != io.EOF {
				return "", false, err
			}
			if f.installerEndedAt.IsZero() {
				// A text without a line break is a line that was cut. It comes
				// again when the log is opened again.
				return "", false, errStreamEnded
			}
			if timestampedLine == "" {
				return "", true, nil
			}
			// The installer did not end its last line with a line break.
		}

		timestamp, line, _ := strings.Cut(timestampedLine, " ")
		lineTime, err := time.Parse(time.RFC3339Nano, timestamp)
		if err != nil {
			// A node writes its own errors in the log, without a timestamp.
			return "", false, fmt.Errorf("error from the node: %s", strings.TrimSpace(timestampedLine))
		}
		if f.position.moveTo(lineTime) {
			return line, false, nil
		}
	}
}

// mustGiveUp reports whether it is useless to open the log again after an error.
// It is, if nemo is not allowed to read it, or if the installer ended so long ago
// that its whole log has arrived.
func (f *logFollower) mustGiveUp(err error) bool {
	if isAccessDenied(err) {
		return true
	}
	return !f.installerEndedAt.IsZero() && time.Since(f.installerEndedAt) >= logGracePeriod
}
