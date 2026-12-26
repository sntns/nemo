package kubernetes_test

import (
	"context"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	"k8s.io/apimachinery/pkg/runtime"
	k8stesting "k8s.io/client-go/testing"

	"github.com/sntns/nemo/next/internal/kubesim"
	"github.com/sntns/nemo/next/pkg/driver"
)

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
