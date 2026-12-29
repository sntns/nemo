package kubernetes_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	k8stesting "k8s.io/client-go/testing"

	"github.com/sntns/nemo/internal/kubesim"
	"github.com/sntns/nemo/pkg/contract"
	"github.com/sntns/nemo/pkg/driver"
	"github.com/sntns/nemo/pkg/driver/kubernetes"
	"github.com/sntns/nemo/pkg/event"
	"github.com/sntns/nemo/pkg/labels"
	"github.com/sntns/nemo/pkg/records"
)

// A cluster may take long to place a pod. Start returns as soon as the cluster has
// all that it needs: a nemo that is killed meanwhile left a run to find.
func TestStartDoesNotWaitForPod(t *testing.T) {
	cluster := newCluster(t)
	var isPending atomic.Bool
	isPending.Store(true)
	cluster.Client.PrependReactor("list", "pods", func(action k8stesting.Action) (bool, runtime.Object, error) {
		return isPending.Load(), newPendingPods(t, action, ""), nil
	})
	kubernetesDriver := newDriver(t, cluster)
	operation := newSucceedOperation("01")

	startContext, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := kubernetesDriver.Start(startContext, operation); err != nil {
		t.Fatal(err)
	}
	if startContext.Err() != nil {
		t.Fatal("expected Start to return before the pod starts")
	}

	isPending.Store(false)
	exit, err := kubernetesDriver.Wait(t.Context(), operation.RunReference, operation.Outputs)
	if err != nil {
		t.Fatal(err)
	}
	if string(exit.Outputs["url"]) != "postgres://db" {
		t.Errorf("expected the output url, got %+v", exit)
	}
}

// The driver emits once why the cluster does not place a pod, and the step of the wait
// ends.
func TestWaitTellsWhyPodIsPending(t *testing.T) {
	cluster := newCluster(t)
	listCount := 0
	cluster.Client.PrependReactor("list", "pods", func(action k8stesting.Action) (bool, runtime.Object, error) {
		listCount++
		return listCount <= 3, newPendingPods(t, action, "0/3 nodes are available: insufficient memory"), nil
	})
	var recorder event.Recorder
	kubernetesDriver := newDriverWithSettings(t, cluster, `{"namespace":"nemo"}`, &recorder)
	operation := newSucceedOperation("01")

	if err := kubernetesDriver.Start(t.Context(), operation); err != nil {
		t.Fatal(err)
	}
	if _, err := kubernetesDriver.Wait(t.Context(), operation.RunReference, operation.Outputs); err != nil {
		t.Fatal(err)
	}

	var steps []string
	for _, recordedEvent := range recorder.Events() {
		step := string(recordedEvent.Action) + " " + string(recordedEvent.Status) + " " + recordedEvent.Text
		steps = append(steps, strings.TrimSpace(step))
	}
	// The reason is cleared if the driver sees the pod between its placement and its
	// start.
	steps = slices.DeleteFunc(steps, func(step string) bool { return step == "wait working" })
	expectedSteps := []string{
		"start working",
		"start done",
		"wait working 0/3 nodes are available: insufficient memory",
		"wait done",
	}
	if !slices.Equal(steps, expectedSteps) {
		t.Errorf("expected %q, got %q", expectedSteps, steps)
	}
}

// The answer to the creation of a Secret may be lost: the pod still gets all of
// them.
func TestStartWithLostSecretAnswers(t *testing.T) {
	cluster := kubesim.New(t)
	stateFile := newRandomBytes(t, 2<<20)
	receivedFiles := make(chan []byte, 1)
	cluster.RegisterProgram("legacy-installer", func(_ context.Context, process *kubesim.Process) int {
		receivedFiles <- process.Files["/cnab/app/porter-state.tgz"]
		return 0
	})
	loseAnswers(cluster)
	operation := newLegacyOperation("01")
	operation.Files = map[string][]byte{"/cnab/app/porter-state.tgz": stateFile}
	operation.Outputs = nil

	result, _, err := runInstaller(t.Context(), newDriver(t, cluster), operation)
	if err != nil {
		t.Fatal(err)
	}

	if result.Status != records.Succeeded {
		t.Fatalf("expected a success, got %+v", result)
	}
	if receivedFile := <-receivedFiles; !bytes.Equal(receivedFile, stateFile) {
		t.Errorf("expected the whole file, got %d bytes of %d", len(receivedFile), len(stateFile))
	}
}

// A cluster that refuses the inputs of a run starts no installer, and nothing is
// left of the run.
func TestRunWithRefusedSecrets(t *testing.T) {
	cluster := newCluster(t)
	cluster.Client.PrependReactor("create", "secrets", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: "secrets"}, "legacy", errors.New("exceeded quota"))
	})
	kubernetesDriver := newDriver(t, cluster)
	operation := newSucceedOperation("01")

	result, _, err := runInstaller(t.Context(), kubernetesDriver, operation)
	if err != nil {
		t.Fatal(err)
	}

	if !result.NeverStarted || !strings.Contains(result.Message, "exceeded quota") {
		t.Errorf("expected an installer that never started, and why, got %+v", result)
	}
	if _, ok := findRunObject(t, kubernetesDriver, operation.RunReference); ok {
		t.Error("expected no Job")
	}
}

// gill prepare refuses a Secret that can be changed.
func TestRunWithFailedPrepare(t *testing.T) {
	cluster := newCluster(t)
	cluster.Client.PrependReactor("create", "secrets", func(action k8stesting.Action) (bool, runtime.Object, error) {
		secret := action.(k8stesting.CreateAction).GetObject().(*corev1.Secret)
		secret.Immutable = nil
		return false, nil, nil
	})

	result, _, err := runInstaller(t.Context(), newDriver(t, cluster), newSucceedOperation("01"))
	if err != nil {
		t.Fatal(err)
	}

	if !result.NeverStarted || !strings.Contains(result.Message, "is mutable") {
		t.Errorf("expected an installer that never started, and why, got %+v", result)
	}
}

// If the cluster refuses to list the pods, the driver does not know whether the
// installer has started. A later command reads how it ended.
func TestWaitWithoutRightToListPods(t *testing.T) {
	cluster := newCluster(t)
	var isRefused atomic.Bool
	isRefused.Store(true)
	cluster.Client.PrependReactor("list", "pods", func(k8stesting.Action) (bool, runtime.Object, error) {
		return isRefused.Load(), nil, apierrors.NewUnauthorized("the token has expired")
	})
	kubernetesDriver := newDriver(t, cluster)
	operation := newSucceedOperation("01")

	_, _, err := runInstaller(t.Context(), kubernetesDriver, operation)
	if err == nil || !strings.Contains(err.Error(), "the token has expired") {
		t.Fatalf("expected the error of the cluster, got %v", err)
	}

	isRefused.Store(false)
	exit, err := kubernetesDriver.Wait(t.Context(), operation.RunReference, operation.Outputs)
	if err != nil {
		t.Fatal(err)
	}
	if string(exit.Outputs["url"]) != "postgres://db" {
		t.Errorf("expected the output url, got %+v", exit)
	}
}

// Outputs that nemo may not read are not lost: they are read once it has the
// right to.
func TestWaitWithoutRightToReadOutputs(t *testing.T) {
	errForbidden := apierrors.NewForbidden(schema.GroupResource{Resource: "pods/log"}, "legacy", errors.New("no"))
	testCases := []struct {
		name string
		// refuse returns the options of a driver that may not read the outputs.
		refuse func(cluster *kubesim.Cluster, isRefused *atomic.Bool) []kubernetes.Option
	}{
		{
			name: "the log is refused",
			refuse: func(*kubesim.Cluster, *atomic.Bool) []kubernetes.Option {
				return []kubernetes.Option{
					kubernetes.WithPodLogOpener(func(context.Context, string, string, *corev1.PodLogOptions) (io.ReadCloser, error) {
						return nil, errForbidden
					}),
				}
			},
		},
		{
			name: "the key is refused",
			refuse: func(cluster *kubesim.Cluster, isRefused *atomic.Bool) []kubernetes.Option {
				cluster.Client.PrependReactor("get", "secrets", func(k8stesting.Action) (bool, runtime.Object, error) {
					return isRefused.Load(), nil, errForbidden
				})
				return nil
			},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			cluster := newCluster(t)
			operation := newSucceedOperation("01")
			firstDriver := newDriver(t, cluster)
			if err := firstDriver.Start(t.Context(), operation); err != nil {
				t.Fatal(err)
			}
			waitUntilExited(t, firstDriver, operation.RunReference)

			var isRefused atomic.Bool
			isRefused.Store(true)
			refusedDriver := newDriver(t, cluster, testCase.refuse(cluster, &isRefused)...)
			_, err := refusedDriver.Wait(t.Context(), operation.RunReference, operation.Outputs)
			if err == nil || !strings.Contains(err.Error(), "forbidden") {
				t.Errorf("expected the error of the cluster, got %v", err)
			}

			isRefused.Store(false)
			exit, err := newDriver(t, cluster).Wait(t.Context(), operation.RunReference, operation.Outputs)
			if err != nil {
				t.Fatal(err)
			}
			if string(exit.Outputs["url"]) != "postgres://db" {
				t.Errorf("expected the output url, got %+v", exit)
			}
		})
	}
}

// The nemo that started an installer has the key of its outputs, and needs no
// right to read a Secret.
func TestRunWithoutRightToReadSecrets(t *testing.T) {
	cluster := newCluster(t)
	cluster.Client.PrependReactor("get", "secrets", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: "secrets"}, "legacy", errors.New("no"))
	})

	result, _, err := runInstaller(t.Context(), newDriver(t, cluster), newSucceedOperation("01"))
	if err != nil {
		t.Fatal(err)
	}

	if result.Status != records.Succeeded || string(result.Outputs["url"]) != "postgres://db" {
		t.Errorf("expected a success with its output, got %+v", result)
	}
}

// Who may read the log of a pod reads none of its outputs: they are sealed under
// a key of that run, which only its Secret has.
func TestSealedOutputs(t *testing.T) {
	cluster := newCluster(t)
	kubernetesDriver := newDriver(t, cluster)
	apiOperation := newSucceedOperation("01")
	apiOperation.Installation = "api"
	webOperation := newSucceedOperation("01")
	webOperation.Installation = "web"
	for _, operation := range []driver.Operation{apiOperation, webOperation} {
		if err := kubernetesDriver.Start(t.Context(), operation); err != nil {
			t.Fatal(err)
		}
		waitUntilExited(t, kubernetesDriver, operation.RunReference)
	}

	// Each run has its key
	secrets, err := cluster.Client.CoreV1().Secrets(namespace).List(t.Context(), metav1.ListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(secrets.Items) != 2 {
		t.Fatalf("expected a Secret for each run, got %d", len(secrets.Items))
	}
	firstKey := secrets.Items[0].Data[contract.RunKeyEntry]
	secondKey := secrets.Items[1].Data[contract.RunKeyEntry]
	if len(firstKey) != 32 || bytes.Equal(firstKey, secondKey) {
		t.Errorf("expected two different keys of 32 bytes, got %d and %d bytes, equal: %t", len(firstKey), len(secondKey), bytes.Equal(firstKey, secondKey))
	}

	// The log has the output, and does not show it
	podName := cluster.WaitForPod(t, namespace, kubernetes.JobName(apiOperation))
	podLog, err := cluster.Logs(t.Context(), namespace, podName, &corev1.PodLogOptions{Container: "installer"})
	if err != nil {
		t.Fatal(err)
	}
	defer podLog.Close()
	printed, err := io.ReadAll(podLog)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(printed), "::nemo-output") || strings.Contains(string(printed), "postgres://db") {
		t.Errorf("expected a sealed output in the log, got %q", printed)
	}

	// Without the key, the outputs are lost and the exit is not
	for _, secret := range secrets.Items {
		if err := cluster.Client.CoreV1().Secrets(namespace).Delete(t.Context(), secret.Name, metav1.DeleteOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	var recorder event.Recorder
	nextDriver := newDriverWithSettings(t, cluster, defaultSettings, &recorder)
	exit, err := nextDriver.Wait(t.Context(), apiOperation.RunReference, apiOperation.Outputs)
	if err != nil {
		t.Fatal(err)
	}
	if exit.Code != 0 || !slices.Equal(exit.LostOutputs, []string{"url"}) {
		t.Errorf("expected a success whose output is lost, got %+v", exit)
	}
	recordedEvents := recorder.Events()
	if len(recordedEvents) != 1 || recordedEvents[0].Kind != event.Warning || !strings.Contains(recordedEvents[0].Text, "not found") {
		t.Errorf("expected a warning that says why, got %+v", recordedEvents)
	}
}

func TestWaitForKilledInstaller(t *testing.T) {
	cluster := kubesim.New(t)
	cluster.RegisterProgram("legacy-installer", func(context.Context, *kubesim.Process) int { return 137 })

	result, _, err := runInstaller(t.Context(), newDriver(t, cluster), newLegacyOperation("01"))
	if err != nil {
		t.Fatal(err)
	}

	expectedMessage := "the installer exited with code 137: OOMKilled"
	if result.Message != expectedMessage {
		t.Errorf("expected %q, got %q", expectedMessage, result.Message)
	}
}

// An evicted pod has no status for its containers.
func TestWaitForEvictedPod(t *testing.T) {
	cluster := newCluster(t)
	kubernetesDriver := newDriver(t, cluster)
	operation := newSucceedOperation("01")
	if err := kubernetesDriver.Start(t.Context(), operation); err != nil {
		t.Fatal(err)
	}
	waitUntilExited(t, kubernetesDriver, operation.RunReference)
	pods := cluster.Client.CoreV1().Pods(namespace)
	pod, err := pods.Get(t.Context(), cluster.WaitForPod(t, namespace, kubernetes.JobName(operation)), metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	pod.Status = corev1.PodStatus{
		Phase:  corev1.PodFailed,
		Reason: "Evicted",
	}
	if _, err := pods.UpdateStatus(t.Context(), pod, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}

	waitContext, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	exit, err := kubernetesDriver.Wait(waitContext, operation.RunReference, operation.Outputs)
	if err != nil {
		t.Fatal(err)
	}

	if exit.Code != -1 || !strings.Contains(exit.Message, "Evicted") {
		t.Errorf("expected an unknown code, and why, got %+v", exit)
	}
}

// The pod of a former run may still be there, under a Job of the same name.
func TestWaitIgnoresPodOfFormerRun(t *testing.T) {
	cluster := newCluster(t)
	kubernetesDriver := newDriver(t, cluster)
	operation := newSucceedOperation("01")
	if err := kubernetesDriver.Start(t.Context(), operation); err != nil {
		t.Fatal(err)
	}
	waitUntilExited(t, kubernetesDriver, operation.RunReference)
	pods := cluster.Client.CoreV1().Pods(namespace)
	pod, err := pods.Get(t.Context(), cluster.WaitForPod(t, namespace, kubernetes.JobName(operation)), metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := pods.Delete(t.Context(), pod.Name, metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	pod.Name = "former"
	pod.UID = ""
	pod.ResourceVersion = ""
	pod.Labels[labels.Run] = "00"
	if _, err := pods.Create(t.Context(), pod, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}

	exit, err := kubernetesDriver.Wait(t.Context(), operation.RunReference, operation.Outputs)
	if err != nil {
		t.Fatal(err)
	}

	if exit.Code != -1 || !slices.Equal(exit.LostOutputs, []string{"url"}) {
		t.Errorf("the pod of the run is gone: expected its output lost, got %+v", exit)
	}
}

func TestRunWithLongLine(t *testing.T) {
	cluster := kubesim.New(t)
	cluster.RegisterProgram("legacy-installer", func(_ context.Context, process *kubesim.Process) int {
		process.PrintLine("%s", strings.Repeat("x", 2<<20))
		process.WriteOutput("/cnab/app/outputs/url", []byte("https://legacy"))
		return 0
	})

	result, printedLines, err := runInstaller(t.Context(), newDriver(t, cluster), newLegacyOperation("01"))
	if err != nil {
		t.Fatal(err)
	}

	if string(result.Outputs["url"]) != "https://legacy" {
		t.Errorf("expected the output after the line, got %+v", result)
	}
	if len(printedLines) != 1 || !strings.HasSuffix(printedLines[0], "[truncated]") {
		t.Errorf("expected one line that is cut, got %d", len(printedLines))
	}
}
