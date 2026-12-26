package kubesim

import (
	"context"
	"io"
	"strings"
	"sync"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

type logLine struct {
	writtenAt time.Time
	text      string
}

type containerLog struct {
	mu       sync.Mutex
	lines    []logLine
	isClosed bool
	// changeSignal is closed, and replaced, at each line.
	changeSignal chan struct{}
}

func (l *containerLog) writeLine(text string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	// A program may go on after its pod.
	if l.isClosed {
		return
	}
	l.lines = append(l.lines, logLine{writtenAt: time.Now(), text: strings.TrimRight(text, "\n")})
	close(l.changeSignal)
	l.changeSignal = make(chan struct{})
}

func (l *containerLog) close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.isClosed {
		return
	}
	l.isClosed = true
	close(l.changeSignal)
}

// Logs reads the log of a container, for WithPodLogOpener of the driver. It gives the
// lines as a cluster does: with their time if asked, and from the second of
// SinceTime.
func (c *Cluster) Logs(ctx context.Context, namespace, pod string, options *corev1.PodLogOptions) (io.ReadCloser, error) {
	c.mu.Lock()
	log, ok := c.containerLogs[namespace+"/"+pod+"/"+options.Container]
	c.mu.Unlock()
	if !ok {
		return nil, apierrors.NewNotFound(schema.GroupResource{Resource: "pods/log"}, pod)
	}
	if _, err := c.Client.CoreV1().Pods(namespace).Get(ctx, pod, metav1.GetOptions{}); err != nil {
		return nil, err
	}

	var since time.Time
	if options.SinceTime != nil {
		since = options.SinceTime.Truncate(time.Second)
	}
	reader, writer := io.Pipe()
	go func() {
		nextLine := 0
		for {
			log.mu.Lock()
			newLines := log.lines[min(nextLine, len(log.lines)):]
			nextLine = len(log.lines)
			isLogClosed := log.isClosed
			changeSignal := log.changeSignal
			log.mu.Unlock()

			for _, line := range newLines {
				if line.writtenAt.Before(since) {
					continue
				}
				text := line.text + "\n"
				if options.Timestamps {
					text = line.writtenAt.Format(time.RFC3339Nano) + " " + text
				}
				if _, err := io.WriteString(writer, text); err != nil {
					return
				}
			}
			if isLogClosed || !options.Follow {
				_ = writer.Close()
				return
			}
			select {
			case <-changeSignal:
			case <-ctx.Done():
				_ = writer.CloseWithError(ctx.Err())
				return
			}
		}
	}()
	return reader, nil
}

// RotateLog drops the first lines of a log, as a node does when it rotates it.
func (c *Cluster) RotateLog(namespace, pod string, lines int) {
	c.mu.Lock()
	log := c.containerLogs[namespace+"/"+pod+"/installer"]
	c.mu.Unlock()

	log.mu.Lock()
	defer log.mu.Unlock()
	log.lines = log.lines[min(lines, len(log.lines)):]
}
