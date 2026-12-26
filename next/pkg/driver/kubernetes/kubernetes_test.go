package kubernetes_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	k8slabels "k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	k8stesting "k8s.io/client-go/testing"

	"github.com/sntns/nemo/next/internal/bus"
	"github.com/sntns/nemo/next/internal/kubesim"
	"github.com/sntns/nemo/next/internal/runner"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/driver/drivertest"
	"github.com/sntns/nemo/next/pkg/driver/kubernetes"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/plugin"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/target"
)

const (
	namespace = "nemo"

	imageDigest = "@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

	defaultSettings = `{"namespace":"nemo","gracePeriod":"1s"}`

	// opaqueBundle is a bundle that nemo did not build, as one of Porter.
	opaqueBundle = `{"schemaVersion":"1.2.0","name":"legacy","version":"1.0.0","invocationImages":[{"imageType":"docker","image":"legacy-installer:1.0.0"}]}`
)

var (
	productionTarget = target.Identity{Kind: "compose", ID: "engine-1"}
	stagingTarget    = target.Identity{Kind: "compose", ID: "engine-2"}
)

func newDriver(t *testing.T, cluster *kubesim.Cluster, options ...kubernetes.Option) *kubernetes.Driver {
	t.Helper()
	return newDriverWithSettings(t, cluster, defaultSettings, event.Discard, options...)
}

// newDriverWithSettings gives the driver a block installer.kubernetes, and who is
// told its events.
func newDriverWithSettings(t *testing.T, cluster *kubesim.Cluster, settings string, events event.Sink, options ...kubernetes.Option) *kubernetes.Driver {
	t.Helper()
	config := plugin.Config{
		Settings: plugin.Settings{
			Place: "installer.kubernetes",
			JSON:  []byte(settings),
		},
		Events: events,
	}
	allOptions := []kubernetes.Option{
		kubernetes.WithClient(cluster.Client),
		kubernetes.WithPodLogOpener(cluster.Logs),
		kubernetes.WithPollInterval(5 * time.Millisecond),
	}
	allOptions = append(allOptions, options...)
	kubernetesDriver, err := kubernetes.New(config, allOptions...)
	if err != nil {
		t.Fatal(err)
	}
	return kubernetesDriver
}

// newLegacyOperation returns an upgrade with the bundle of another tool.
func newLegacyOperation(run string) driver.Operation {
	return driver.Operation{
		RunReference: driver.RunReference{
			Stack:        "shop",
			Installation: "legacy",
			RunID:        run,
			Target:       productionTarget,
		},
		Action:   "upgrade",
		Modifies: true,
		Image:    "legacy-installer" + imageDigest,
		Bundle:   []byte(opaqueBundle),
		Environment: map[string]string{
			"REGION":      "gra",
			"CNAB_ACTION": "upgrade",
		},
		Outputs: map[string]string{
			"porter-state": "/cnab/app/outputs/porter-state.tgz",
			"url":          "/cnab/app/outputs/url",
		},
	}
}

// newSucceedOperation returns an upgrade whose installer is that of the suite
// which succeeds.
func newSucceedOperation(run string) driver.Operation {
	operation := newLegacyOperation(run)
	operation.Image = drivertest.SucceedImage + imageDigest
	operation.Outputs = map[string]string{"url": "/cnab/app/outputs/url"}
	return operation
}

// newCluster returns a cluster that has the images of the suite.
func newCluster(t *testing.T) *kubesim.Cluster {
	t.Helper()
	cluster := kubesim.New(t)
	cluster.RegisterProgram(drivertest.SucceedImage, func(_ context.Context, process *kubesim.Process) int {
		process.PrintLine("installing")
		process.WriteOutput("/cnab/app/outputs/url", []byte("postgres://db"))
		return 0
	})
	cluster.RegisterProgram(drivertest.FailImage, func(_ context.Context, process *kubesim.Process) int {
		process.WriteOutput("/cnab/app/outputs/partial", []byte("half"))
		return 1
	})
	cluster.RegisterProgram(drivertest.SleepImage, func(ctx context.Context, process *kubesim.Process) int {
		process.PrintLine("waiting")
		select {
		case <-process.StopRequested:
			time.Sleep(drivertest.StopDuration)
		case <-ctx.Done():
		}
		process.PrintLine("stopped")
		process.WriteOutput("/cnab/app/outputs/partial", []byte("half"))
		return 143
	})
	return cluster
}

// loseAnswers has the connection of a cluster drop as it answers the creation of
// a Secret, the last thing that a pod waits for, and be down for the next list of
// pods.
func loseAnswers(cluster *kubesim.Cluster) {
	errConnectionReset := errors.New("read tcp 10.0.0.2:51234->10.0.0.9:6443: connection reset by peer")
	isDown := false
	cluster.Client.PrependReactor("create", "secrets", func(action k8stesting.Action) (bool, runtime.Object, error) {
		createAction := action.(k8stesting.CreateAction)
		err := cluster.Client.Tracker().Create(createAction.GetResource(), createAction.GetObject(), createAction.GetNamespace())
		if err != nil {
			return true, nil, err
		}
		isDown = true
		return true, nil, errConnectionReset
	})
	cluster.Client.PrependReactor("list", "pods", func(k8stesting.Action) (bool, runtime.Object, error) {
		wasDown := isDown
		isDown = false
		return wasDown, nil, errConnectionReset
	})
}

// newPendingPods returns the pod that a list asks for, not placed yet, with the
// reason of the cluster.
func newPendingPods(t *testing.T, action k8stesting.Action, reason string) *corev1.PodList {
	t.Helper()
	selector := action.(k8stesting.ListAction).GetListRestrictions().Labels.String()
	podLabels, err := k8slabels.ConvertSelectorToLabelsMap(selector)
	if err != nil {
		t.Error(err)
	}
	return &corev1.PodList{
		Items: []corev1.Pod{
			{
				ObjectMeta: metav1.ObjectMeta{Labels: podLabels},
				Status: corev1.PodStatus{
					Phase: corev1.PodPending,
					Conditions: []corev1.PodCondition{
						{
							Type:    corev1.PodScheduled,
							Status:  corev1.ConditionFalse,
							Message: reason,
						},
					},
				},
			},
		},
	}
}

func newRandomBytes(t *testing.T, size int) []byte {
	t.Helper()
	data := make([]byte, size)
	if _, err := rand.Read(data); err != nil {
		t.Fatal(err)
	}
	return data
}

// runInstaller runs an installer to its end as nemo does, and returns the lines
// that it printed.
func runInstaller(ctx context.Context, kubernetesDriver driver.Driver, operation driver.Operation) (runner.Result, []string, error) {
	var recorder event.Recorder
	nemoRunner := runner.Runner{
		Driver: kubernetesDriver,
		Events: bus.New(&recorder, operation.Stack, "up", time.Now),
	}
	result, err := nemoRunner.Run(ctx, operation, false, nil)
	var printedLines []string
	for _, recordedEvent := range recorder.Events() {
		if recordedEvent.Kind == event.Log {
			printedLines = append(printedLines, recordedEvent.Text)
		}
	}
	return result, printedLines, err
}

func findRunObject(t *testing.T, kubernetesDriver driver.Driver, runReference driver.RunReference) (driver.RunObject, bool) {
	t.Helper()
	runObjects, err := kubernetesDriver.List(t.Context(), runReference.Stack, runReference.Target)
	if err != nil {
		t.Fatal(err)
	}
	for _, runObject := range runObjects {
		if runObject.RunReference == runReference {
			return runObject, true
		}
	}
	return driver.RunObject{}, false
}

func waitUntilExited(t *testing.T, kubernetesDriver driver.Driver, runReference driver.RunReference) driver.RunObject {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		runObject, ok := findRunObject(t, kubernetesDriver, runReference)
		if ok && runObject.State == driver.StateExited {
			return runObject
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("expected the run %s to exit", runReference.RunID)
	return driver.RunObject{}
}

func TestDriver(t *testing.T) {
	drivertest.TestDriver(t, drivertest.Harness{
		Open: func(t *testing.T) driver.Driver {
			return newDriver(t, newCluster(t))
		},
		OpenWithLostAnswers: func(t *testing.T) driver.Driver {
			cluster := newCluster(t)
			loseAnswers(cluster)
			return newDriver(t, cluster)
		},
		SucceedImage: drivertest.SucceedImage + imageDigest,
		FailImage:    drivertest.FailImage + imageDigest,
		SleepImage:   drivertest.SleepImage + imageDigest,
		MissingImage: drivertest.MissingImage + imageDigest,
	})
}

// A bundle of Porter takes large files, and its state is an output that the next
// run is given back.
func TestRunPorterBundle(t *testing.T) {
	const stateSize = 5 << 19
	cluster := kubesim.New(t)
	kubernetesDriver := newDriver(t, cluster)
	variablesFile := newRandomBytes(t, 3<<20)
	var previousState []byte
	cluster.RegisterProgram("legacy-installer", func(_ context.Context, process *kubesim.Process) int {
		if process.Env["REGION"] != "gra" || !bytes.Equal(process.Files["/cnab/app/tfvars"], variablesFile) {
			process.PrintLine("inputs differ")
			return 2
		}
		if !bytes.Equal(process.Files["/porter/state.tgz"], previousState) {
			process.PrintLine("state differs")
			return 3
		}
		process.WriteOutput("/cnab/app/outputs/porter-state.tgz", newRandomBytes(t, stateSize))
		process.WriteOutput("/cnab/app/outputs/url", []byte("https://legacy.example.com"))
		process.PrintLine("upgraded")
		return 0
	})

	for _, run := range []string{"01", "02"} {
		operation := newLegacyOperation(run)
		operation.Files = map[string][]byte{"/cnab/app/tfvars": variablesFile}
		if previousState != nil {
			operation.Files["/porter/state.tgz"] = previousState
		}

		result, printedLines, err := runInstaller(t.Context(), kubernetesDriver, operation)
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != records.Succeeded {
			t.Fatalf("run %s: expected a success, got %s with the lines %q", run, result.Status, printedLines)
		}
		if len(result.Outputs["porter-state"]) != stateSize || len(result.LostOutputs) > 0 {
			t.Fatalf("run %s: expected the whole state, got %d bytes and the lost outputs %q", run, len(result.Outputs["porter-state"]), result.LostOutputs)
		}
		for _, line := range printedLines {
			if strings.HasPrefix(line, "::nemo-output") {
				t.Fatalf("run %s: expected no sealed output in the log, got %.40s", run, line)
			}
		}

		runObject, ok := findRunObject(t, kubernetesDriver, operation.RunReference)
		if !ok || runObject.State != driver.StateExited {
			t.Fatalf("run %s: expected a Job that ended, got %+v", run, runObject)
		}
		if err := kubernetesDriver.Remove(t.Context(), operation.RunReference); err != nil {
			t.Fatal(err)
		}
		previousState = result.Outputs["porter-state"]
	}

	for _, preparedPod := range cluster.ListPreparedPods() {
		if !strings.HasPrefix(preparedPod.GillImage, kubernetes.DefaultGillImage+":") {
			t.Errorf("expected the default image of gill, got %s", preparedPod.GillImage)
		}
		if len(preparedPod.Secrets) < 4 {
			t.Errorf("expected 3 MiB of inputs in several Secrets, got %d", len(preparedPod.Secrets))
		}
		for secretName, size := range preparedPod.Secrets {
			if size > 1<<20 {
				t.Errorf("expected at most 1 MiB in the Secret %s, got %d bytes", secretName, size)
			}
		}
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		jobs, err := cluster.Client.BatchV1().Jobs(namespace).List(t.Context(), metav1.ListOptions{})
		if err != nil {
			t.Fatal(err)
		}
		secrets, err := cluster.Client.CoreV1().Secrets(namespace).List(t.Context(), metav1.ListOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if len(jobs.Items) == 0 && len(secrets.Items) == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("expected no Job and no Secret, got %d and %d", len(jobs.Items), len(secrets.Items))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// A nemo that is killed leaves its Job. The next one finds it by its labels, reads
// its exit and its outputs in the log, and removes it.
func TestReadRunOfKilledNemo(t *testing.T) {
	// Given a run whose nemo was killed
	cluster := kubesim.New(t)
	release := make(chan struct{})
	cluster.RegisterProgram("legacy-installer", func(_ context.Context, process *kubesim.Process) int {
		<-release
		process.WriteOutput("/cnab/app/outputs/porter-state.tgz", []byte("state-2"))
		process.WriteOutput("/cnab/app/outputs/url", []byte("https://legacy"))
		return 0
	})
	operation := newLegacyOperation("01")
	if err := newDriver(t, cluster).Start(t.Context(), operation); err != nil {
		t.Fatal(err)
	}
	nextDriver := newDriver(t, cluster)

	// Then the next nemo finds that it runs
	runObjects, err := nextDriver.List(t.Context(), "shop", productionTarget)
	if err != nil {
		t.Fatal(err)
	}
	if len(runObjects) != 1 || runObjects[0].State != driver.StateRunning {
		t.Fatalf("expected one running run object, got %+v", runObjects)
	}
	if !runObjects[0].Modifies || runObjects[0].Action != "upgrade" {
		t.Fatalf("expected what Start was given, got %+v", runObjects[0])
	}
	shortContext, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := nextDriver.Wait(shortContext, operation.RunReference, operation.Outputs); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("the installer works: expected that the wait is given up, got %v", err)
	}

	// And reads its end
	close(release)
	waitUntilExited(t, nextDriver, operation.RunReference)
	exit, err := nextDriver.Wait(t.Context(), operation.RunReference, operation.Outputs)
	if err != nil {
		t.Fatal(err)
	}
	if exit.Code != 0 || string(exit.Outputs["porter-state"]) != "state-2" || len(exit.LostOutputs) != 0 {
		t.Fatalf("expected a success with its outputs, got %+v", exit)
	}

	// And says which outputs are lost once the node has dropped the start of the log
	cluster.RotateLog(namespace, cluster.WaitForPod(t, namespace, kubernetes.JobName(operation)), 1)
	exit, err = nextDriver.Wait(t.Context(), operation.RunReference, operation.Outputs)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(exit.LostOutputs, "porter-state") {
		t.Fatalf("expected the output porter-state lost, got %+v", exit)
	}

	// And removes it
	if err := nextDriver.Remove(t.Context(), operation.RunReference); err != nil {
		t.Fatal(err)
	}
	if _, err := nextDriver.Wait(t.Context(), operation.RunReference, nil); !errors.Is(err, errdefs.ErrNotFound) {
		t.Fatalf("expected not found, got %v", err)
	}
}

// The user reads what to do about the other run, and can type the command.
func TestStartBesideAnotherRun(t *testing.T) {
	kubernetesDriver := newDriver(t, newCluster(t))
	operation := newSucceedOperation("01")
	if err := kubernetesDriver.Start(t.Context(), operation); err != nil {
		t.Fatal(err)
	}

	err := kubernetesDriver.Start(t.Context(), newSucceedOperation("02"))

	if !errors.Is(err, errdefs.ErrAlreadyExists) {
		t.Fatalf("expected already exists, got %v", err)
	}
	jobName := kubernetes.JobName(operation)
	expectedText := "another run of legacy is still in the cluster, in job " + jobName +
		": wait until it ends, or stop it with: kubectl --namespace nemo patch job " + jobName
	if !strings.Contains(err.Error(), expectedText) {
		t.Errorf("expected %q, got %q", expectedText, err)
	}
}

func TestReadRunAfterTTL(t *testing.T) {
	cluster := newCluster(t)
	kubernetesDriver := newDriver(t, cluster)
	operation := newSucceedOperation("01")
	if err := kubernetesDriver.Start(t.Context(), operation); err != nil {
		t.Fatal(err)
	}
	waitUntilExited(t, kubernetesDriver, operation.RunReference)

	cluster.ExpireJob(t, namespace, kubernetes.JobName(operation))

	if _, err := kubernetesDriver.Wait(t.Context(), operation.RunReference, nil); !errors.Is(err, errdefs.ErrNotFound) {
		t.Fatalf("expected not found, got %v", err)
	}
}

// One namespace of a cluster may run the installers of the stack shop on staging,
// and those of the stack shop on production: neither sees the other's.
func TestRunsOnTwoTargets(t *testing.T) {
	kubernetesDriver := newDriver(t, newCluster(t))
	productionOperation := newSucceedOperation("01")
	if err := kubernetesDriver.Start(t.Context(), productionOperation); err != nil {
		t.Fatal(err)
	}
	waitUntilExited(t, kubernetesDriver, productionOperation.RunReference)
	stagingOperation := productionOperation
	stagingOperation.Target = stagingTarget

	runObjects, err := kubernetesDriver.List(t.Context(), "shop", stagingTarget)
	if err != nil {
		t.Fatal(err)
	}
	if len(runObjects) != 0 {
		t.Fatalf("expected no run of production in staging, got %+v", runObjects)
	}

	if err := kubernetesDriver.Remove(t.Context(), stagingOperation.RunReference); err != nil {
		t.Fatal(err)
	}
	if _, ok := findRunObject(t, kubernetesDriver, productionOperation.RunReference); !ok {
		t.Fatal("expected the run of production to remain")
	}

	if err := kubernetesDriver.Start(t.Context(), stagingOperation); err != nil {
		t.Fatalf("expected a start beside the run of production, got %v", err)
	}
}

// A person can type the command as it is, and it does what Stop does.
func TestListStopCommand(t *testing.T) {
	cluster := newCluster(t)
	kubernetesDriver := newDriverWithSettings(t, cluster, `{"namespace":"nemo","context":"ci"}`, event.Discard)
	operation := newSucceedOperation("01")
	if err := kubernetesDriver.Start(t.Context(), operation); err != nil {
		t.Fatal(err)
	}

	runObject, ok := findRunObject(t, kubernetesDriver, operation.RunReference)

	if !ok {
		t.Fatal("expected the run in the list")
	}
	expectedCommand := "kubectl --context ci --namespace nemo patch job " + kubernetes.JobName(operation) + ` --patch '{"spec":{"activeDeadlineSeconds":1}}'`
	if runObject.StopCommand != expectedCommand {
		t.Errorf("expected %q, got %q", expectedCommand, runObject.StopCommand)
	}
}
