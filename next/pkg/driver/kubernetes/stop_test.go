package kubernetes_test

import (
	"context"
	"errors"
	"net"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	k8stesting "k8s.io/client-go/testing"

	"github.com/sntns/nemo/next/internal/kubesim"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/records"
)

// ^C puts the deadline of the Job in the past. The cluster sends SIGTERM, which
// gill entrypoint passes on: the bundle finishes its state, and nemo reads it.
func TestCancelRun(t *testing.T) {
	cluster := kubesim.New(t)
	started := make(chan struct{})
	cluster.RegisterProgram("legacy-installer", func(_ context.Context, process *kubesim.Process) int {
		close(started)
		<-process.StopRequested
		process.WriteOutput("/cnab/app/outputs/porter-state.tgz", []byte("finished"))
		return 143
	})
	kubernetesDriver := newDriver(t, cluster)
	operation := newLegacyOperation("01")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		<-started
		cancel()
	}()

	result, _, err := runInstaller(ctx, kubernetesDriver, operation)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != records.Canceled || string(result.Outputs["porter-state"]) != "finished" {
		t.Fatalf("expected a canceled run with its state, got %+v", result)
	}

	runObject, ok := findRunObject(t, kubernetesDriver, operation.RunReference)
	if !ok || runObject.State != driver.StateExited {
		t.Fatalf("expected a Job that ended, got %+v", runObject)
	}

	// The pod is gone with its log: a later command cannot read the outputs.
	exit, err := kubernetesDriver.Wait(t.Context(), operation.RunReference, map[string]string{"porter-state": "/cnab/app/outputs/porter-state.tgz"})
	if err != nil {
		t.Fatal(err)
	}
	if exit.Code != -1 || !slices.Equal(exit.LostOutputs, []string{"porter-state"}) {
		t.Errorf("read later: expected the state lost, got %+v", exit)
	}
	if err := kubernetesDriver.Remove(t.Context(), operation.RunReference); err != nil {
		t.Fatal(err)
	}
}

func TestCancelRunThatIgnoresSIGTERM(t *testing.T) {
	cluster := kubesim.New(t)
	cluster.SetGracePeriod(50 * time.Millisecond)
	cluster.RegisterProgram("legacy-installer", func(ctx context.Context, _ *kubesim.Process) int {
		<-ctx.Done()
		return 0
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	time.AfterFunc(100*time.Millisecond, cancel)

	result, _, err := runInstaller(ctx, newDriver(t, cluster), newLegacyOperation("01"))
	if err != nil {
		t.Fatal(err)
	}

	if result.Status != records.Canceled || len(result.Outputs) != 0 {
		t.Errorf("expected a canceled run without outputs, got %+v", result)
	}
}

// Once the cluster may have all that the pod needs, the installer may run: it is
// stopped, and what it wrote is read.
func TestCancelRunWhilePodStarts(t *testing.T) {
	const (
		secretsAreCreated  = "the Secrets are created"
		connectionIsLost   = "the pod starts, and the answer to the last Secret is lost"
		podIsPending       = "the pod is pending"
		podStarts          = "the pod starts"
		podIsNotShownStill = "the pod started, and the cluster does not show it yet"
	)
	testCases := []struct {
		name                 string
		expectedNeverStarted bool
		expectedOutput       string
		expectedLostOutputs  []string
	}{
		{
			name:                 secretsAreCreated,
			expectedNeverStarted: true,
		},
		{
			name:           connectionIsLost,
			expectedOutput: "half",
		},
		{
			// Nobody saw what the installer wrote.
			name:                podIsPending,
			expectedLostOutputs: []string{"partial"},
		},
		{
			name:           podStarts,
			expectedOutput: "half",
		},
		{
			name:           podIsNotShownStill,
			expectedOutput: "half",
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			cluster := kubesim.New(t)
			installerStarted := make(chan struct{})
			cluster.RegisterProgram("legacy-installer", func(_ context.Context, process *kubesim.Process) int {
				process.PrintLine("waiting")
				close(installerStarted)
				<-process.StopRequested
				process.WriteOutput("/cnab/app/outputs/partial", []byte("half"))
				return 143
			})
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			cancelOnceStarted := func() {
				select {
				case <-installerStarted:
					cancel()
				default:
				}
			}

			cluster.Client.PrependReactor("create", "secrets", func(action k8stesting.Action) (bool, runtime.Object, error) {
				switch testCase.name {
				case secretsAreCreated:
					cancel()
					return true, nil, context.Canceled
				case connectionIsLost:
					createAction := action.(k8stesting.CreateAction)
					err := cluster.Client.Tracker().Create(createAction.GetResource(), createAction.GetObject(), createAction.GetNamespace())
					if err != nil && !apierrors.IsAlreadyExists(err) {
						t.Error(err)
					}
					cancelOnceStarted()
					return true, nil, errors.New("connection reset by peer")
				default:
					return false, nil, nil
				}
			})
			var isPatched atomic.Bool
			cluster.Client.PrependReactor("patch", "jobs", func(k8stesting.Action) (bool, runtime.Object, error) {
				isPatched.Store(true)
				return false, nil, nil
			})
			pendingPods := &corev1.PodList{
				Items: []corev1.Pod{
					{
						Status: corev1.PodStatus{Phase: corev1.PodPending},
					},
				},
			}
			cluster.Client.PrependReactor("list", "pods", func(k8stesting.Action) (bool, runtime.Object, error) {
				cancelOnceStarted()
				if ctx.Err() == nil {
					return true, pendingPods, nil
				}
				switch testCase.name {
				case podIsPending:
					if isPatched.Load() {
						return true, &corev1.PodList{}, nil
					}
					return true, pendingPods, nil
				case podIsNotShownStill:
					if isPatched.Load() {
						return false, nil, nil
					}
					return true, pendingPods, nil
				default:
					return false, nil, nil
				}
			})
			kubernetesDriver := newDriver(t, cluster)
			operation := newLegacyOperation("01")
			operation.Outputs = map[string]string{"partial": "/cnab/app/outputs/partial"}

			result, printedLines, err := runInstaller(ctx, kubernetesDriver, operation)
			if err != nil {
				t.Fatal(err)
			}

			if result.Status != records.Canceled || result.NeverStarted != testCase.expectedNeverStarted {
				t.Fatalf("expected a canceled run, never started %t, got %+v", testCase.expectedNeverStarted, result)
			}
			if _, ok := findRunObject(t, kubernetesDriver, operation.RunReference); !ok {
				t.Error("expected the Job to remain")
			}
			if testCase.expectedLostOutputs != nil && !slices.Equal(result.LostOutputs, testCase.expectedLostOutputs) {
				t.Errorf("expected %q lost, got %+v", testCase.expectedLostOutputs, result)
			}
			if testCase.expectedOutput != "" {
				if string(result.Outputs["partial"]) != testCase.expectedOutput {
					t.Errorf("expected the output %q, got %+v", testCase.expectedOutput, result)
				}
				if !slices.Equal(printedLines, []string{"waiting"}) {
					t.Errorf("expected its line, got %q", printedLines)
				}
			}
		})
	}
}

// An installer that ran and was stopped while nobody could see it, and whose pod
// is deleted, is not one that never started.
func TestRunStoppedWhileUnseen(t *testing.T) {
	cluster := kubesim.New(t)
	var isAway atomic.Bool
	isAway.Store(true)
	cluster.Client.PrependReactor("list", "pods", func(k8stesting.Action) (bool, runtime.Object, error) {
		return isAway.Load(), nil, apierrors.NewServiceUnavailable("the network is cut")
	})
	operation := newLegacyOperation("01")
	otherDriver := newDriver(t, cluster)
	cluster.RegisterProgram("legacy-installer", func(_ context.Context, process *kubesim.Process) int {
		go func() {
			if _, err := otherDriver.Stop(context.Background(), operation.RunReference); err != nil {
				t.Error(err)
			}
			isAway.Store(false)
		}()
		<-process.StopRequested
		return 143
	})

	result, _, err := runInstaller(t.Context(), newDriver(t, cluster), operation)
	if err != nil {
		t.Fatal(err)
	}

	if result.NeverStarted || len(result.LostOutputs) != len(operation.Outputs) {
		t.Errorf("expected a run whose outputs are lost, got %+v", result)
	}
}

// An installer that could not be stopped still changes the target, and its run is
// recorded as canceled. The driver emits a warning about it.
func TestCancelRunWithRefusedPatch(t *testing.T) {
	cluster := kubesim.New(t)
	started := make(chan struct{})
	cluster.RegisterProgram("legacy-installer", func(context.Context, *kubesim.Process) int {
		close(started)
		time.Sleep(300 * time.Millisecond)
		return 0
	})
	cluster.Client.PrependReactor("patch", "jobs", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("jobs is forbidden")
	})
	var recorder event.Recorder
	kubernetesDriver := newDriverWithSettings(t, cluster, defaultSettings, &recorder)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		<-started
		cancel()
	}()

	if _, _, err := runInstaller(ctx, kubernetesDriver, newLegacyOperation("01")); err != nil {
		t.Fatal(err)
	}

	var warnings []string
	for _, recordedEvent := range recorder.Events() {
		if recordedEvent.Kind == event.Warning && recordedEvent.RunID == "01" {
			warnings = append(warnings, recordedEvent.Text)
		}
	}
	expectedWarnings := []string{"could not stop the installer: jobs is forbidden"}
	if !slices.Equal(warnings, expectedWarnings) {
		t.Errorf("expected %q, got %q", expectedWarnings, warnings)
	}
}

// The driver says that an installer did not end in time only if the cluster
// answers. The timeout of a connection is another error.
func TestStopTimeout(t *testing.T) {
	_, errDialTimeout := net.DialTimeout("tcp", "127.0.0.1:1", time.Nanosecond)
	testCases := []struct {
		name                string
		clusterError        error
		expectedStopTimeout bool
	}{
		{
			name:                "the cluster answers",
			expectedStopTimeout: true,
		},
		{
			name:                "the cluster does not answer",
			clusterError:        errDialTimeout,
			expectedStopTimeout: false,
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				cluster := kubesim.New(t)
				cluster.SetGracePeriod(time.Hour)
				started := make(chan struct{})
				cluster.RegisterProgram("legacy-installer", func(context.Context, *kubesim.Process) int {
					close(started)
					time.Sleep(10 * time.Minute)
					return 0
				})
				kubernetesDriver := newDriver(t, cluster)
				operation := newLegacyOperation("01")
				if err := kubernetesDriver.Start(t.Context(), operation); err != nil {
					t.Fatal(err)
				}
				<-started
				var isAway atomic.Bool
				isAway.Store(testCase.clusterError != nil)
				cluster.Client.PrependReactor("get", "jobs", func(k8stesting.Action) (bool, runtime.Object, error) {
					return isAway.Load(), nil, testCase.clusterError
				})

				_, err := kubernetesDriver.Stop(t.Context(), operation.RunReference)

				if err == nil {
					t.Error("expected an error while the installer runs, got none")
				}
				if errors.Is(err, driver.ErrStopTimeout) != testCase.expectedStopTimeout {
					t.Errorf("expected the stop timeout %t, got %v", testCase.expectedStopTimeout, err)
				}

				// The installer ends before the test does.
				isAway.Store(false)
				time.Sleep(10 * time.Minute)
			})
		})
	}
}

// An installer that does not stop, as on a node that died, is not said to be
// removed: its Job stays, and the next command finds it.
func TestRemoveTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cluster := kubesim.New(t)
		cluster.SetGracePeriod(time.Hour)
		started := make(chan struct{})
		cluster.RegisterProgram("legacy-installer", func(context.Context, *kubesim.Process) int {
			close(started)
			time.Sleep(time.Minute)
			return 0
		})
		kubernetesDriver := newDriver(t, cluster)
		operation := newLegacyOperation("01")
		if err := kubernetesDriver.Start(t.Context(), operation); err != nil {
			t.Fatal(err)
		}
		<-started

		err := kubernetesDriver.Remove(t.Context(), operation.RunReference)

		if !errors.Is(err, driver.ErrStopTimeout) {
			t.Fatalf("expected the stop timeout, got %v", err)
		}
		if !strings.Contains(err.Error(), "is still being deleted") {
			t.Errorf("expected an error about the Job that remains, got %v", err)
		}
		runObject, ok := findRunObject(t, kubernetesDriver, operation.RunReference)
		if !ok || runObject.State != driver.StateRunning {
			t.Errorf("expected the Job of a running installer, got %+v", runObject)
		}

		time.Sleep(time.Minute)
		if runObject, ok := findRunObject(t, kubernetesDriver, operation.RunReference); ok {
			t.Errorf("expected no Job after the end of the installer, got %+v", runObject)
		}
	})
}

// The Job of the next run has the same name. If another nemo starts it as soon as
// the former Job is gone, Remove does not wait for it.
func TestRemoveWhileNextRunStarts(t *testing.T) {
	cluster := newCluster(t)
	kubernetesDriver := newDriver(t, cluster)
	operation := newSucceedOperation("01")
	if err := kubernetesDriver.Start(t.Context(), operation); err != nil {
		t.Fatal(err)
	}
	waitUntilExited(t, kubernetesDriver, operation.RunReference)
	cluster.Client.PrependReactor("get", "jobs", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, &batchv1.Job{ObjectMeta: metav1.ObjectMeta{UID: "next"}}, nil
	})

	if err := kubernetesDriver.Remove(t.Context(), operation.RunReference); err != nil {
		t.Errorf("expected Remove to end once the former Job is gone, got %v", err)
	}
}
