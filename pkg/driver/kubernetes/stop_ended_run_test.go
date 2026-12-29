package kubernetes_test

import (
	"context"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	"k8s.io/apimachinery/pkg/runtime"
	k8stesting "k8s.io/client-go/testing"

	"github.com/sntns/nemo/internal/kubesim"
	"github.com/sntns/nemo/pkg/driver"
	"github.com/sntns/nemo/pkg/event"
)

// A container that the cluster adds to the pod may run after the installer has ended, so the
// Job does not end.
func TestStopEndedRunWhoseJobDoesNotEnd(t *testing.T) {
	cluster := kubesim.New(t)
	cluster.RegisterProgram("legacy-installer", func(context.Context, *kubesim.Process) int { return 0 })
	cluster.Client.PrependReactor("update", "jobs", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, &batchv1.Job{}, nil
	})
	kubernetesDriver := newDriverWithSettings(t, cluster, `{"namespace":"nemo","gracePeriod":"10ms"}`, event.Discard)
	operation := newLegacyOperation("01")
	if err := kubernetesDriver.Start(t.Context(), operation); err != nil {
		t.Fatal(err)
	}
	if _, err := kubernetesDriver.Wait(t.Context(), operation.RunReference, nil); err != nil {
		t.Fatal(err)
	}

	stopped, err := kubernetesDriver.Stop(t.Context(), operation.RunReference)
	if err != nil {
		t.Fatal(err)
	}
	if stopped {
		t.Error("expected that Stop did not stop the installer, got that it did")
	}
}

// A cluster writes the end of a Job some time after its pod has ended. A Stop in
// between did not stop the installer, which succeeded.
func TestStopRunThatSucceedsMeanwhile(t *testing.T) {
	cluster := kubesim.New(t)
	stopAsked := make(chan struct{})
	cluster.RegisterProgram("legacy-installer", func(context.Context, *kubesim.Process) int {
		<-stopAsked
		return 0
	})
	cluster.Client.PrependReactor("patch", "jobs", func(k8stesting.Action) (bool, runtime.Object, error) {
		close(stopAsked)
		return true, &batchv1.Job{}, nil
	})
	kubernetesDriver := newDriver(t, cluster)
	operation := newLegacyOperation("01")
	if err := kubernetesDriver.Start(t.Context(), operation); err != nil {
		t.Fatal(err)
	}

	stopped, err := kubernetesDriver.Stop(t.Context(), operation.RunReference)
	if err != nil {
		t.Fatal(err)
	}
	if stopped {
		t.Error("expected that Stop did not stop the installer, got that it did")
	}
	runObject, ok := findRunObject(t, kubernetesDriver, operation.RunReference)
	if !ok || runObject.State != driver.StateExited {
		t.Errorf("expected a run that ended, got %+v", runObject)
	}
}
