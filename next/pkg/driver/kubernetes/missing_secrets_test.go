package kubernetes_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	k8stesting "k8s.io/client-go/testing"

	"github.com/sntns/nemo/next/internal/kubesim"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/driver/kubernetes"
)

// startWithoutLastSecret starts a run whose nemo is killed before it creates the
// last Secret of its inputs.
func startWithoutLastSecret(t *testing.T, cluster *kubesim.Cluster, operation driver.Operation) {
	t.Helper()
	killContext, kill := context.WithCancel(t.Context())
	defer kill()
	secretCount := 0
	isKilled := false
	cluster.Client.PrependReactor("create", "secrets", func(k8stesting.Action) (bool, runtime.Object, error) {
		if isKilled {
			return false, nil, nil
		}
		secretCount++
		if secretCount < 2 {
			return false, nil, nil
		}
		isKilled = true
		kill()
		return true, nil, context.Canceled
	})
	// The first Secret has the key and the index, the second one has the file.
	operation.Files = map[string][]byte{"/cnab/app/large": newRandomBytes(t, 768<<10)}
	if err := newDriver(t, cluster).Start(killContext, operation); err != nil {
		t.Fatal(err)
	}
}

// A nemo that is killed between the Job and its last Secret leaves a pod that
// waits for this Secret until the deadline of the Job. Its installer never starts.
func TestReadRunWithoutLastSecret(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// Given a run whose nemo was killed
		cluster := newCluster(t)
		operation := newSucceedOperation("01")
		operation.Deadline = time.Hour
		startWithoutLastSecret(t, cluster, operation)
		nextDriver := newDriver(t, cluster, kubernetes.WithPollInterval(time.Second))

		// Then the next nemo first takes it for a run that is about to start
		runObject, ok := findRunObject(t, nextDriver, operation.RunReference)
		if !ok || runObject.State != driver.StateRunning {
			t.Errorf("expected a run that is going to start, got %+v", runObject)
		}

		// And a moment later, for a run that never started
		time.Sleep(2 * time.Minute)
		runObject, ok = findRunObject(t, nextDriver, operation.RunReference)
		if !ok || runObject.State != driver.StateExited || !runObject.EndedAt.IsZero() {
			t.Errorf("expected a run that exited at no time, got %+v", runObject)
		}
		waitContext, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		exit, err := nextDriver.Wait(waitContext, operation.RunReference, operation.Outputs)
		if err != nil {
			t.Fatal(err)
		}
		if !exit.NeverStarted || exit.Code != -1 || len(exit.LostOutputs) > 0 {
			t.Errorf("expected an installer that never started, got %+v", exit)
		}

		// And removes it
		if err := nextDriver.Remove(t.Context(), operation.RunReference); err != nil {
			t.Fatal(err)
		}
		if _, ok := findRunObject(t, nextDriver, operation.RunReference); ok {
			t.Error("expected no Job")
		}
	})
}

// The deadline of the Job may pass before the next nemo comes.
func TestReadRunWithoutLastSecretAfterStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cluster := newCluster(t)
		operation := newSucceedOperation("01")
		startWithoutLastSecret(t, cluster, operation)
		nextDriver := newDriver(t, cluster, kubernetes.WithPollInterval(time.Second))
		if _, err := nextDriver.Stop(t.Context(), operation.RunReference); err != nil {
			t.Fatal(err)
		}

		exit, err := nextDriver.Wait(t.Context(), operation.RunReference, operation.Outputs)
		if err != nil {
			t.Fatal(err)
		}

		if !exit.NeverStarted || len(exit.LostOutputs) > 0 {
			t.Errorf("expected an installer that never started, got %+v", exit)
		}
	})
}

// An account that may not read the Secrets cannot tell that one is missing: the
// installer may have run.
func TestReadStoppedRunWithoutRightToReadSecrets(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cluster := newCluster(t)
		cluster.Client.PrependReactor("get", "secrets", func(k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: "secrets"}, "legacy", errors.New("no"))
		})
		operation := newSucceedOperation("01")
		startWithoutLastSecret(t, cluster, operation)
		nextDriver := newDriver(t, cluster, kubernetes.WithPollInterval(time.Second))
		time.Sleep(2 * time.Minute)
		runObject, ok := findRunObject(t, nextDriver, operation.RunReference)
		if !ok || runObject.State != driver.StateRunning {
			t.Errorf("expected a Job that has not ended, got %+v", runObject)
		}
		if _, err := nextDriver.Stop(t.Context(), operation.RunReference); err != nil {
			t.Fatal(err)
		}

		exit, err := nextDriver.Wait(t.Context(), operation.RunReference, operation.Outputs)
		if err != nil {
			t.Fatal(err)
		}

		if exit.NeverStarted || len(exit.LostOutputs) != 1 {
			t.Errorf("expected a run whose output is lost, got %+v", exit)
		}
	})
}

// A pod that waits for its place for a long time has all its Secrets: its
// installer still starts.
func TestWaitForPodThatIsPendingForLong(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cluster := newCluster(t)
		placedAt := time.Now().Add(30 * time.Minute)
		cluster.Client.PrependReactor("list", "pods", func(action k8stesting.Action) (bool, runtime.Object, error) {
			return time.Now().Before(placedAt), newPendingPods(t, action, "0/3 nodes are available"), nil
		})
		kubernetesDriver := newDriver(t, cluster, kubernetes.WithPollInterval(time.Second))
		operation := newSucceedOperation("01")
		if err := kubernetesDriver.Start(t.Context(), operation); err != nil {
			t.Fatal(err)
		}
		secrets, err := cluster.Client.CoreV1().Secrets(namespace).List(t.Context(), metav1.ListOptions{})
		if err != nil || len(secrets.Items) == 0 {
			t.Fatalf("expected the Secrets of the run, got %v", err)
		}

		exit, err := kubernetesDriver.Wait(t.Context(), operation.RunReference, operation.Outputs)
		if err != nil {
			t.Fatal(err)
		}

		if string(exit.Outputs["url"]) != "postgres://db" {
			t.Errorf("expected the output url, got %+v", exit)
		}
	})
}
