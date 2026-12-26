package kubernetes_test

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	k8stesting "k8s.io/client-go/testing"

	"github.com/sntns/nemo/next/internal/bus"
	"github.com/sntns/nemo/next/internal/kubesim"
	"github.com/sntns/nemo/next/internal/runner"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/driver/kubernetes"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/records"
)

// slowInstallerLines are what the slow installer prints: two lines at once, every
// ten seconds, for a minute. It then writes its output.
var slowInstallerLines = []string{
	"one", "and one",
	"two", "and two",
	"three", "and three",
	"four", "and four",
	"five", "and five",
	"six", "and six",
}

func newSlowOperation() driver.Operation {
	operation := newLegacyOperation("01")
	operation.Image = "slow" + imageDigest
	operation.Outputs = map[string]string{"url": "/cnab/app/outputs/url"}
	return operation
}

// slowRun is how a run of the slow installer ended, with what was printed and the
// warnings of nemo.
type slowRun struct {
	result       runner.Result
	err          error
	printedLines []string
	warnings     []string
}

func runSlowInstaller(ctx context.Context, t *testing.T, cluster *kubesim.Cluster, podLogOpener kubernetes.PodLogOpener) slowRun {
	t.Helper()
	cluster.RegisterProgram("slow", func(_ context.Context, process *kubesim.Process) int {
		for linePair := range slices.Chunk(slowInstallerLines, 2) {
			process.PrintLine("%s", linePair[0])
			process.PrintLine("%s", linePair[1])
			time.Sleep(10 * time.Second)
		}
		process.WriteOutput("/cnab/app/outputs/url", []byte("postgres://db"))
		return 0
	})
	var recorder event.Recorder
	kubernetesDriver := newDriverWithSettings(t, cluster, defaultSettings, &recorder,
		kubernetes.WithPodLogOpener(podLogOpener),
		kubernetes.WithPollInterval(time.Second),
	)
	operation := newSlowOperation()
	nemoRunner := runner.Runner{
		Driver: kubernetesDriver,
		Events: bus.New(&recorder, operation.Stack, "up", time.Now),
	}

	run := slowRun{}
	run.result, run.err = nemoRunner.Run(ctx, operation, false, nil)
	for _, recordedEvent := range recorder.Events() {
		if recordedEvent.Kind == event.Log {
			run.printedLines = append(run.printedLines, recordedEvent.Text)
		}
		if recordedEvent.Kind == event.Warning {
			run.warnings = append(run.warnings, recordedEvent.Text)
		}
	}
	return run
}

// cutLog is a log whose end is an error.
type cutLog struct {
	io.Reader
	io.Closer
	endError error
}

func (l cutLog) Read(buffer []byte) (int, error) {
	readCount, err := l.Reader.Read(buffer)
	if errors.Is(err, io.EOF) {
		err = l.endError
	}
	return readCount, err
}

// newSilentLog returns a log that stays open and gives nothing, until its context
// ends.
func newSilentLog(ctx context.Context) io.ReadCloser {
	pipeReader, pipeWriter := io.Pipe()
	context.AfterFunc(ctx, func() { pipeWriter.CloseWithError(ctx.Err()) })
	return pipeReader
}

// swapLineTimes gives a log the timestamps of a node that reads stdout and stderr
// apart: the first of two lines that are printed at once has the later time.
func swapLineTimes(podLog io.ReadCloser) io.ReadCloser {
	pipeReader, pipeWriter := io.Pipe()
	go func() {
		defer podLog.Close()
		scanner := bufio.NewScanner(podLog)
		for scanner.Scan() {
			timestamp, line, _ := strings.Cut(scanner.Text(), " ")
			lineTime, err := time.Parse(time.RFC3339Nano, timestamp)
			if err != nil {
				pipeWriter.CloseWithError(err)
				return
			}
			if !strings.HasPrefix(line, "and ") {
				lineTime = lineTime.Add(time.Millisecond)
			}
			if _, err := io.WriteString(pipeWriter, lineTime.Format(time.RFC3339Nano)+" "+line+"\n"); err != nil {
				return
			}
		}
		pipeWriter.CloseWithError(scanner.Err())
	}()
	return pipeReader
}

// removeLastNewline gives the log of an installer that did not end its last line.
func removeLastNewline(podLog io.ReadCloser) (io.ReadCloser, error) {
	defer podLog.Close()
	content, err := io.ReadAll(podLog)
	if err != nil {
		return nil, err
	}
	return io.NopCloser(bytes.NewReader(bytes.TrimSuffix(content, []byte("\n")))), nil
}

// cutLogAfter gives a log up to the first time that a text is in it.
func cutLogAfter(podLog io.ReadCloser, text string) (io.ReadCloser, error) {
	defer podLog.Close()
	content, err := io.ReadAll(podLog)
	if err != nil {
		return nil, err
	}
	textIndex := bytes.Index(content, []byte(text))
	if textIndex >= 0 {
		content = content[:textIndex+len(text)]
	}
	return io.NopCloser(bytes.NewReader(content)), nil
}

// Whatever a cluster does to a log that is followed costs no line and no output,
// and is not worth a warning.
func TestFollowLog(t *testing.T) {
	testCases := []struct {
		name string
		// openFollowedLog returns what the cluster gives for a log to follow. openLog
		// opens it, followed or as it is now.
		openFollowedLog func(ctx context.Context, openLog func(isFollowed bool) (io.ReadCloser, error)) (io.ReadCloser, error)
	}{
		{
			name: "whole",
			openFollowedLog: func(_ context.Context, openLog func(bool) (io.ReadCloser, error)) (io.ReadCloser, error) {
				return openLog(true)
			},
		},
		{
			name: "closed while the installer works",
			openFollowedLog: func(_ context.Context, openLog func(bool) (io.ReadCloser, error)) (io.ReadCloser, error) {
				return openLog(false)
			},
		},
		{
			name: "cut while the installer works",
			openFollowedLog: func(_ context.Context, openLog func(bool) (io.ReadCloser, error)) (io.ReadCloser, error) {
				podLog, err := openLog(false)
				if err != nil {
					return nil, err
				}
				return cutLog{
					Reader:   podLog,
					Closer:   podLog,
					endError: errors.New("http2: client connection lost"),
				}, nil
			},
		},
		{
			name: "cut in a timestamp",
			openFollowedLog: func(_ context.Context, openLog func(bool) (io.ReadCloser, error)) (io.ReadCloser, error) {
				podLog, err := openLog(false)
				if err != nil {
					return nil, err
				}
				return cutLogAfter(podLog, " one\n2000-")
			},
		},
		{
			name: "cut in a line",
			openFollowedLog: func(_ context.Context, openLog func(bool) (io.ReadCloser, error)) (io.ReadCloser, error) {
				podLog, err := openLog(false)
				if err != nil {
					return nil, err
				}
				return cutLogAfter(podLog, " and")
			},
		},
		{
			name: "never opened",
			openFollowedLog: func(context.Context, func(bool) (io.ReadCloser, error)) (io.ReadCloser, error) {
				return nil, apierrors.NewInternalError(errors.New("dial tcp 10.0.0.5:10250: i/o timeout"))
			},
		},
		{
			name: "ended by an error of the node",
			openFollowedLog: func(_ context.Context, openLog func(bool) (io.ReadCloser, error)) (io.ReadCloser, error) {
				podLog, err := openLog(false)
				if err != nil {
					return nil, err
				}
				return cutLog{
					Reader:   io.MultiReader(podLog, strings.NewReader("failed to create fsnotify watcher: too many open files")),
					Closer:   podLog,
					endError: io.EOF,
				}, nil
			},
		},
		{
			name: "left open after the end of the installer",
			openFollowedLog: func(ctx context.Context, openLog func(bool) (io.ReadCloser, error)) (io.ReadCloser, error) {
				podLog, err := openLog(false)
				if err != nil {
					return nil, err
				}
				return cutLog{
					Reader:   io.MultiReader(podLog, newSilentLog(ctx)),
					Closer:   podLog,
					endError: io.EOF,
				}, nil
			},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				cluster := kubesim.New(t)
				startedAt := time.Now()

				run := runSlowInstaller(t.Context(), t, cluster, func(ctx context.Context, namespace string, podName string, options *corev1.PodLogOptions) (io.ReadCloser, error) {
					openLog := func(isFollowed bool) (io.ReadCloser, error) {
						logOptions := *options
						logOptions.Follow = isFollowed
						podLog, err := cluster.Logs(ctx, namespace, podName, &logOptions)
						if err != nil {
							return nil, err
						}
						return swapLineTimes(podLog), nil
					}
					if options.Follow {
						return testCase.openFollowedLog(ctx, openLog)
					}
					podLog, err := openLog(false)
					if err != nil {
						return nil, err
					}
					return removeLastNewline(podLog)
				})

				if run.err != nil {
					t.Fatal(run.err)
				}
				if run.result.Status != records.Succeeded {
					t.Errorf("expected a success, got %+v", run.result)
				}
				if string(run.result.Outputs["url"]) != "postgres://db" || len(run.result.LostOutputs) > 0 {
					t.Errorf("expected the output url, got %+v", run.result)
				}
				if !slices.Equal(run.printedLines, slowInstallerLines) {
					t.Errorf("expected the lines %q, got %q", slowInstallerLines, run.printedLines)
				}
				if len(run.warnings) > 0 {
					t.Errorf("expected no warning, got %q", run.warnings)
				}
				// The installer works for a minute.
				if duration := time.Since(startedAt); duration > 2*time.Minute {
					t.Errorf("expected the end of the installer within two minutes, got %s", duration)
				}
			})
		})
	}
}

// The log of an installer that has ended may come a moment later. Its outputs are
// in it.
func TestFollowLogThatIsLate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cluster := kubesim.New(t)
		var openCount atomic.Int32

		run := runSlowInstaller(t.Context(), t, cluster, func(ctx context.Context, namespace string, podName string, options *corev1.PodLogOptions) (io.ReadCloser, error) {
			if options.Follow || openCount.Add(1) <= 2 {
				return nil, apierrors.NewInternalError(errors.New("dial tcp 10.0.0.5:10250: i/o timeout"))
			}
			return cluster.Logs(ctx, namespace, podName, options)
		})

		if run.err != nil {
			t.Fatal(run.err)
		}
		if string(run.result.Outputs["url"]) != "postgres://db" {
			t.Errorf("expected the output url, got %+v", run.result)
		}
		if len(run.warnings) > 0 {
			t.Errorf("expected no warning, got %q", run.warnings)
		}
	})
}

// A node that never gives the log costs the outputs of a run, not its exit, and a
// warning says why.
func TestFollowLogThatCannotBeRead(t *testing.T) {
	testCases := []struct {
		name           string
		podLogOpener   kubernetes.PodLogOpener
		expectedReason string
	}{
		{
			name: "the node does not answer",
			podLogOpener: func(context.Context, string, string, *corev1.PodLogOptions) (io.ReadCloser, error) {
				return nil, apierrors.NewInternalError(errors.New("dial tcp 10.0.0.5:10250: i/o timeout"))
			},
			expectedReason: "i/o timeout",
		},
		{
			name: "the node gives nothing",
			podLogOpener: func(ctx context.Context, _ string, _ string, _ *corev1.PodLogOptions) (io.ReadCloser, error) {
				return newSilentLog(ctx), nil
			},
			expectedReason: "sent nothing for 3s",
		},
		{
			name: "the node gives its own error",
			podLogOpener: func(context.Context, string, string, *corev1.PodLogOptions) (io.ReadCloser, error) {
				return io.NopCloser(strings.NewReader("failed to create fsnotify watcher\n")), nil
			},
			expectedReason: "error from the node: failed to create fsnotify watcher",
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				run := runSlowInstaller(t.Context(), t, kubesim.New(t), testCase.podLogOpener)

				if run.err != nil {
					t.Fatal(run.err)
				}
				if run.result.Code != 0 || !slices.Equal(run.result.LostOutputs, []string{"url"}) {
					t.Errorf("expected the code 0 and the output lost, got %+v", run.result)
				}
				slices.Sort(run.warnings)
				if len(run.warnings) != 2 {
					t.Fatalf("expected a warning for the outputs and one for the lines, got %q", run.warnings)
				}
				if !strings.HasPrefix(run.warnings[0], "could not read the outputs of the installer: ") || !strings.HasSuffix(run.warnings[0], testCase.expectedReason) {
					t.Errorf("expected a warning for the outputs with %q, got %q", testCase.expectedReason, run.warnings[0])
				}
				if !strings.HasPrefix(run.warnings[1], "the log of the installer is incomplete: ") || !strings.HasSuffix(run.warnings[1], testCase.expectedReason) {
					t.Errorf("expected a warning for the lines with %q, got %q", testCase.expectedReason, run.warnings[1])
				}
			})
		})
	}
}

// A log that nemo may not read is not waited for: the command ends while the
// installer works.
func TestFollowLogThatIsRefused(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		startedAt := time.Now()

		run := runSlowInstaller(t.Context(), t, kubesim.New(t), func(context.Context, string, string, *corev1.PodLogOptions) (io.ReadCloser, error) {
			return nil, apierrors.NewForbidden(schema.GroupResource{Resource: "pods/log"}, "legacy", errors.New("no"))
		})

		if run.err == nil || !strings.Contains(run.err.Error(), "forbidden") {
			t.Errorf("expected the error of the cluster, got %v", run.err)
		}
		if duration := time.Since(startedAt); duration > 10*time.Second {
			t.Errorf("expected the end of the command within ten seconds, got %s", duration)
		}

		// The installer ends before the test does.
		time.Sleep(time.Minute)
	})
}

// A cluster that is away for a moment is waited for.
func TestRunWhileClusterIsAway(t *testing.T) {
	testCases := []struct {
		name         string
		clusterError error
	}{
		{
			name:         "the API server restarts",
			clusterError: apierrors.NewServiceUnavailable("apiserver is shutting down"),
		},
		{
			name:         "the network is down",
			clusterError: errors.New("dial tcp: connection refused"),
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				cluster := kubesim.New(t)
				var errorCount atomic.Int32
				time.AfterFunc(15*time.Second, func() { errorCount.Store(20) })
				cluster.Client.PrependReactor("get", "pods", func(k8stesting.Action) (bool, runtime.Object, error) {
					return errorCount.Add(-1) >= 0, nil, testCase.clusterError
				})

				run := runSlowInstaller(t.Context(), t, cluster, cluster.Logs)

				if run.err != nil {
					t.Fatal(run.err)
				}
				if string(run.result.Outputs["url"]) != "postgres://db" {
					t.Errorf("expected the output url, got %+v", run.result)
				}
				if !slices.Equal(run.printedLines, slowInstallerLines) {
					t.Errorf("expected the lines %q, got %q", slowInstallerLines, run.printedLines)
				}
				if len(run.warnings) > 0 {
					t.Errorf("expected no warning, got %q", run.warnings)
				}
			})
		})
	}
}

// A cluster that refuses is not waited for, nor one that is away when the command
// is stopped. The command says what the cluster said, and leaves the run, which
// the next command reads.
func TestRunWhileClusterRefuses(t *testing.T) {
	testCases := []struct {
		name          string
		clusterError  error
		isCanceled    bool
		expectedError string
	}{
		{
			name:          "the token expired",
			clusterError:  apierrors.NewUnauthorized("the token has expired"),
			expectedError: "the token has expired",
		},
		{
			name:          "the account may not",
			clusterError:  apierrors.NewForbidden(schema.GroupResource{Resource: "pods"}, "legacy", errors.New("no")),
			expectedError: "forbidden",
		},
		{
			name:          "the network is down, and the command is stopped",
			clusterError:  errors.New("dial tcp: connection refused"),
			isCanceled:    true,
			expectedError: "connection refused",
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				cluster := kubesim.New(t)
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				var isRefusing atomic.Bool
				time.AfterFunc(15*time.Second, func() {
					isRefusing.Store(true)
					if testCase.isCanceled {
						cancel()
					}
				})
				refuse := func(k8stesting.Action) (bool, runtime.Object, error) {
					return isRefusing.Load(), nil, testCase.clusterError
				}
				cluster.Client.PrependReactor("get", "pods", refuse)
				if testCase.isCanceled {
					cluster.Client.PrependReactor("*", "jobs", refuse)
				}

				run := runSlowInstaller(ctx, t, cluster, cluster.Logs)

				if run.err == nil || !strings.Contains(run.err.Error(), testCase.expectedError) {
					t.Fatalf("expected %q, got %v", testCase.expectedError, run.err)
				}

				isRefusing.Store(false)
				operation := newSlowOperation()
				exit, err := newDriver(t, cluster).Wait(t.Context(), operation.RunReference, operation.Outputs)
				if err != nil {
					t.Fatal(err)
				}
				if string(exit.Outputs["url"]) != "postgres://db" {
					t.Errorf("read later: expected the output url, got %+v", exit)
				}
			})
		})
	}
}
