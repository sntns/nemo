package docker_test

import (
	"archive/tar"
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sntns/nemo/internal/bus"
	"github.com/sntns/nemo/internal/runner"
	"github.com/sntns/nemo/pkg/driver"
	"github.com/sntns/nemo/pkg/driver/docker"
	"github.com/sntns/nemo/pkg/driver/drivertest"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/event"
	"github.com/sntns/nemo/pkg/records"
	"github.com/sntns/nemo/pkg/target"
)

func newOperation(image string) driver.Operation {
	return driver.Operation{
		RunReference: driver.RunReference{
			Stack:        "shop",
			Installation: "database",
			RunID:        "01",
			Target:       target.Identity{Kind: "swarm", ID: "k2x9"},
		},
		Action:   "install",
		Modifies: true,
		Image:    image,
		Bundle:   []byte(`{"schemaVersion":"1.2.0","name":"database","version":"1.0.0","invocationImages":[{"imageType":"docker","image":"db:1.0.0"}]}`),
		Outputs:  map[string]string{"url": "/cnab/app/outputs/url"},
	}
}

// runInstaller runs an installer to its end as nemo does, and returns the lines
// that it printed.
func runInstaller(ctx context.Context, dockerDriver driver.Driver, operation driver.Operation) (runner.Result, []string, error) {
	var recorder event.Recorder
	nemoRunner := runner.Runner{
		Driver: dockerDriver,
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

func TestDriver(t *testing.T) {
	for _, logDriver := range []string{"json-file", "syslog", ""} {
		t.Run("log driver "+logDriver, func(t *testing.T) {
			drivertest.TestDriver(t, drivertest.Harness{
				Open: func(*testing.T) driver.Driver {
					return docker.New(target.Endpoint{}, newFakeDocker(logDriver))
				},
				OpenWithLostAnswers: func(*testing.T) driver.Driver {
					return docker.New(target.Endpoint{}, &lossyDocker{fakeDocker: newFakeDocker(logDriver)})
				},
				SucceedImage: drivertest.SucceedImage + imageDigest,
				FailImage:    drivertest.FailImage + imageDigest,
				SleepImage:   drivertest.SleepImage + imageDigest,
				MissingImage: drivertest.MissingImage + imageDigest,
			})
		})
	}
}

func TestRunInstaller(t *testing.T) {
	canceledContext, cancel := context.WithCancel(t.Context())
	cancel()
	testCases := []struct {
		name                   string
		ctx                    context.Context
		image                  string
		expectedStatus         records.RunStatus
		expectedExit           driver.Exit
		expectedLines          []string
		expectedContainerCount int
	}{
		{
			name:           "succeed",
			ctx:            t.Context(),
			image:          drivertest.SucceedImage + imageDigest,
			expectedStatus: records.Succeeded,
			expectedExit: driver.Exit{
				Outputs: map[string][]byte{"url": []byte("postgres://db")},
			},
			expectedLines:          []string{"installing"},
			expectedContainerCount: 1,
		},
		{
			name:           "fail",
			ctx:            t.Context(),
			image:          drivertest.FailImage + imageDigest,
			expectedStatus: records.Failed,
			expectedExit: driver.Exit{
				Code:    1,
				Message: "the installer exited with code 1",
			},
			expectedLines:          []string{"failing"},
			expectedContainerCount: 1,
		},
		{
			name:           "canceled before",
			ctx:            canceledContext,
			image:          drivertest.SucceedImage + imageDigest,
			expectedStatus: records.Canceled,
			expectedExit: driver.Exit{
				Code:         -1,
				Message:      "canceled before the installer started",
				NeverStarted: true,
			},
			expectedContainerCount: 0,
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			dockerEngine := newFakeDocker("json-file")

			result, printedLines, err := runInstaller(testCase.ctx, docker.New(target.Endpoint{}, dockerEngine), newOperation(testCase.image))
			if err != nil {
				t.Fatal(err)
			}

			if result.Status != testCase.expectedStatus {
				t.Errorf("expected the status %s, got %s", testCase.expectedStatus, result.Status)
			}
			if result.Code != testCase.expectedExit.Code || result.Message != testCase.expectedExit.Message {
				t.Errorf("expected %+v, got %+v", testCase.expectedExit, result.Exit)
			}
			if result.NeverStarted != testCase.expectedExit.NeverStarted {
				t.Errorf("expected %+v, got %+v", testCase.expectedExit, result.Exit)
			}
			if string(result.Outputs["url"]) != string(testCase.expectedExit.Outputs["url"]) || len(result.LostOutputs) > 0 {
				t.Errorf("expected %+v, got %+v", testCase.expectedExit, result.Exit)
			}
			if !slices.Equal(printedLines, testCase.expectedLines) {
				t.Errorf("expected the lines %q, got %q", testCase.expectedLines, printedLines)
			}
			// The container stays until the caller has recorded the run.
			if len(dockerEngine.containers) != testCase.expectedContainerCount {
				t.Errorf("expected %d containers, got %d", testCase.expectedContainerCount, len(dockerEngine.containers))
			}
		})
	}
}

// Before its installer started, a run that is canceled leaves nothing. After, the
// installer is stopped, and what it wrote is read.
func TestCancelRun(t *testing.T) {
	testCases := []struct {
		name string
		// cancelAt has the Docker cancel the context at a moment of the run.
		cancelAt             func(dockerEngine *fakeDocker, cancel func())
		image                string
		expectedNeverStarted bool
		expectedStatus       records.RunStatus
		expectedCode         int
		expectedOutput       string
		expectedLines        []string
	}{
		{
			name: "when the image is pulled",
			cancelAt: func(dockerEngine *fakeDocker, cancel func()) {
				dockerEngine.beforeCalls["ImageInspect"] = cancel
			},
			image:                drivertest.SleepImage + imageDigest,
			expectedNeverStarted: true,
			expectedStatus:       records.Canceled,
			expectedCode:         -1,
		},
		{
			name: "when the container is created",
			cancelAt: func(dockerEngine *fakeDocker, cancel func()) {
				dockerEngine.beforeCalls["ContainerCreate"] = cancel
			},
			image:                drivertest.SleepImage + imageDigest,
			expectedNeverStarted: true,
			expectedStatus:       records.Canceled,
			expectedCode:         -1,
		},
		{
			name: "when the inputs are copied",
			cancelAt: func(dockerEngine *fakeDocker, cancel func()) {
				dockerEngine.beforeCalls["CopyToContainer"] = cancel
			},
			image:                drivertest.SleepImage + imageDigest,
			expectedNeverStarted: true,
			expectedStatus:       records.Canceled,
			expectedCode:         -1,
		},
		{
			name: "before the container is started",
			cancelAt: func(dockerEngine *fakeDocker, cancel func()) {
				dockerEngine.beforeCalls["ContainerStart"] = cancel
			},
			image:                drivertest.SleepImage + imageDigest,
			expectedNeverStarted: true,
			expectedStatus:       records.Canceled,
			expectedCode:         -1,
		},
		{
			name: "when the container is starting",
			cancelAt: func(dockerEngine *fakeDocker, cancel func()) {
				dockerEngine.afterStart = cancel
			},
			image:          drivertest.SleepImage + imageDigest,
			expectedStatus: records.Canceled,
			expectedCode:   143,
			expectedOutput: "half",
			expectedLines:  []string{"waiting", "stopped"},
		},
		{
			name: "when the installer works",
			cancelAt: func(dockerEngine *fakeDocker, cancel func()) {
				sleepInstaller := dockerEngine.images[drivertest.SleepImage+imageDigest]
				dockerEngine.images[drivertest.SleepImage+imageDigest] = func(runningContainer *fakeContainer, terminated <-chan struct{}) int {
					time.AfterFunc(20*time.Millisecond, cancel)
					return sleepInstaller(runningContainer, terminated)
				}
			},
			image:          drivertest.SleepImage + imageDigest,
			expectedStatus: records.Canceled,
			expectedCode:   143,
			expectedOutput: "half",
			expectedLines:  []string{"waiting", "stopped"},
		},
		{
			name: "when the outputs are read",
			cancelAt: func(dockerEngine *fakeDocker, cancel func()) {
				dockerEngine.beforeCalls["CopyFromContainer"] = cancel
			},
			image:          drivertest.SucceedImage + imageDigest,
			expectedStatus: records.Succeeded,
			expectedLines:  []string{"installing"},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			dockerEngine := newFakeDocker("local")
			testCase.cancelAt(dockerEngine, cancel)
			operation := newOperation(testCase.image)
			operation.Outputs = map[string]string{"partial": "/cnab/app/outputs/partial"}

			result, printedLines, err := runInstaller(ctx, docker.New(target.Endpoint{}, dockerEngine), operation)
			if err != nil {
				t.Fatal(err)
			}

			if result.NeverStarted != testCase.expectedNeverStarted {
				t.Errorf("expected never started %t, got %+v", testCase.expectedNeverStarted, result)
			}
			if result.Status != testCase.expectedStatus || result.Code != testCase.expectedCode {
				t.Errorf("expected %s with the code %d, got %+v", testCase.expectedStatus, testCase.expectedCode, result)
			}
			if string(result.Outputs["partial"]) != testCase.expectedOutput || len(result.LostOutputs) > 0 {
				t.Errorf("expected the output %q, got %+v", testCase.expectedOutput, result)
			}
			if !slices.Equal(printedLines, testCase.expectedLines) {
				t.Errorf("expected the lines %q, got %q", testCase.expectedLines, printedLines)
			}
			expectedContainerCount := 1
			if testCase.expectedNeverStarted {
				expectedContainerCount = 0
			}
			if len(dockerEngine.containers) != expectedContainerCount {
				t.Errorf("expected %d containers, got %d", expectedContainerCount, len(dockerEngine.containers))
			}
		})
	}
}

// Docker may start the installer though its answer is lost: the run goes on.
func TestRunInstallerWithLostStartAnswer(t *testing.T) {
	testCases := []struct {
		name         string
		isBackAtOnce bool
	}{
		{
			name:         "the connection is back at once",
			isBackAtOnce: true,
		},
		{
			name:         "the connection is down for the next request",
			isBackAtOnce: false,
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			dockerEngine := &lossyDocker{
				fakeDocker:   newFakeDocker("local"),
				isBackAtOnce: testCase.isBackAtOnce,
			}

			result, printedLines, err := runInstaller(t.Context(), docker.New(target.Endpoint{}, dockerEngine), newOperation(drivertest.SucceedImage+imageDigest))
			if err != nil {
				t.Fatal(err)
			}

			if result.Status != records.Succeeded || string(result.Outputs["url"]) != "postgres://db" {
				t.Errorf("expected a success with its output, got %+v", result)
			}
			if !slices.Equal(printedLines, []string{"installing"}) {
				t.Errorf("expected its line, got %q", printedLines)
			}
		})
	}
}

// The log driver is the choice of who runs the Docker: the driver keeps it, and
// one that cannot be read fails no run.
func TestRunInstallerWithoutLogs(t *testing.T) {
	dockerEngine := newFakeDocker("none")

	result, printedLines, err := runInstaller(t.Context(), docker.New(target.Endpoint{}, dockerEngine), newOperation(drivertest.SucceedImage+imageDigest))
	if err != nil {
		t.Fatal(err)
	}

	if result.Status != records.Succeeded || string(result.Outputs["url"]) != "postgres://db" {
		t.Errorf("expected a success with its output, got %+v", result)
	}
	if len(printedLines) != 1 || !strings.Contains(printedLines[0], "the log driver of this Docker cannot be read") {
		t.Errorf("expected why there are no lines, got %q", printedLines)
	}
	for _, createdContainer := range dockerEngine.containers {
		logConfig := createdContainer.createOptions.HostConfig.LogConfig
		if logConfig.Type != "" || len(logConfig.Config) > 0 {
			t.Errorf("expected the default log driver, got %+v", logConfig)
		}
	}
}

// A run that a killed nemo left is read by the next one: when and how it ended,
// its lines and its outputs.
func TestReadExitedRun(t *testing.T) {
	dockerEngine := newFakeDocker("json-file")
	operation := newOperation(drivertest.FailImage + imageDigest)
	operation.Outputs = map[string]string{"partial": "/cnab/app/outputs/partial"}
	startExitedRun(t, dockerEngine, operation)
	dockerDriver := docker.New(target.Endpoint{}, dockerEngine)

	runObjects, err := dockerDriver.List(t.Context(), operation.Stack, operation.Target)
	if err != nil {
		t.Fatal(err)
	}
	if len(runObjects) != 1 || runObjects[0].State != driver.StateExited {
		t.Fatalf("expected one run object that exited, got %+v", runObjects)
	}
	for _, exitedContainer := range dockerEngine.containers {
		if !runObjects[0].EndedAt.Equal(exitedContainer.endedAt) {
			t.Errorf("expected the end %s, got %s", exitedContainer.endedAt, runObjects[0].EndedAt)
		}
	}

	exit, err := dockerDriver.Wait(t.Context(), runObjects[0].RunReference, operation.Outputs)
	if err != nil {
		t.Fatal(err)
	}
	if exit.Code != 1 || string(exit.Outputs["partial"]) != "half" {
		t.Errorf("expected the code 1 with its output, got %+v", exit)
	}

	logs, err := dockerDriver.Logs(t.Context(), runObjects[0].RunReference)
	if err != nil {
		t.Fatal(err)
	}
	defer logs.Close()
	printed, err := io.ReadAll(logs)
	if err != nil {
		t.Fatal(err)
	}
	if string(printed) != "failing\n" {
		t.Errorf("expected its line, got %q", printed)
	}
}

// startExitedRun leaves the container of a run whose installer has ended.
func startExitedRun(t *testing.T, dockerEngine *fakeDocker, operation driver.Operation) {
	t.Helper()
	dockerDriver := docker.New(target.Endpoint{}, dockerEngine)
	if err := dockerDriver.Start(t.Context(), operation); err != nil {
		t.Fatal(err)
	}
	if _, err := dockerDriver.Wait(t.Context(), operation.RunReference, nil); err != nil {
		t.Fatal(err)
	}
}

// Docker's client may end the logs without an error when their context is canceled. They are
// not complete.
func TestLogsCanceledWithoutError(t *testing.T) {
	dockerEngine := newFakeDocker("json-file")
	operation := newOperation(drivertest.FailImage + imageDigest)
	startExitedRun(t, dockerEngine, operation)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	logs, err := docker.New(target.Endpoint{}, dockerEngine).Logs(ctx, operation.RunReference)
	if err != nil {
		t.Fatal(err)
	}
	defer logs.Close()
	cancel()
	_, err = io.ReadAll(logs)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("expected context.Canceled, got %v", err)
	}
}

// Only a container that is gone is a run that left nothing. Whatever else hides
// the end of a run, or its outputs, is an error, and the container stays.
func TestReadExitedRunWithErrors(t *testing.T) {
	errConnectionCut := errors.New("error during connect: unexpected EOF")
	testCases := []struct {
		name            string
		callErrors      map[string]error
		expectedError   error
		expectedWarning string
	}{
		{
			name:          "the wait is cut",
			callErrors:    map[string]error{"ContainerWait": errConnectionCut},
			expectedError: errConnectionCut,
		},
		{
			name:          "the copy of the outputs is cut",
			callErrors:    map[string]error{"CopyFromContainer": errConnectionCut},
			expectedError: errConnectionCut,
		},
		{
			name:            "the log is cut",
			callErrors:      map[string]error{"ContainerLogs": errConnectionCut},
			expectedWarning: "log of the installer is incomplete: reading the log of the installer: " + errConnectionCut.Error(),
		},
		{
			name: "the container is removed before its outputs are read",
			callErrors: map[string]error{
				"CopyFromContainer": errdefs.Errorf(errdefs.ErrNotFound, "no such container"),
				"ContainerInspect":  errdefs.Errorf(errdefs.ErrNotFound, "no such container"),
			},
			expectedError: errdefs.ErrNotFound,
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			dockerEngine := newFakeDocker("json-file")
			operation := newOperation(drivertest.FailImage + imageDigest)
			startExitedRun(t, dockerEngine, operation)
			dockerEngine.callErrors = testCase.callErrors
			var recorder event.Recorder
			nemoRunner := runner.Runner{
				Driver: docker.New(target.Endpoint{}, dockerEngine),
				Events: bus.New(&recorder, operation.Stack, "up", time.Now),
			}

			result, err := nemoRunner.ReadResult(t.Context(), operation.RunReference, operation.Outputs, false)

			if !errors.Is(err, testCase.expectedError) {
				t.Fatalf("expected %v, got %v", testCase.expectedError, err)
			}
			isExpectedNotFound := errors.Is(testCase.expectedError, errdefs.ErrNotFound)
			if errdefs.IsNotFound(err) != isExpectedNotFound {
				t.Errorf("expected another kind of error, got %v", err)
			}
			if err == nil && result.Code != 1 {
				t.Errorf("expected the code 1, got %+v", result)
			}
			if testCase.expectedWarning != "" {
				recordedEvents := recorder.Events()
				if len(recordedEvents) != 1 || recordedEvents[0].Kind != event.Warning {
					t.Fatalf("expected one warning, got %+v", recordedEvents)
				}
				if !strings.Contains(recordedEvents[0].Text, testCase.expectedWarning) {
					t.Errorf("expected the warning %q, got %q", testCase.expectedWarning, recordedEvents[0].Text)
				}
			}
		})
	}
}

func TestWaitWithoutContainer(t *testing.T) {
	operation := newOperation(drivertest.SucceedImage + imageDigest)
	dockerDriver := docker.New(target.Endpoint{}, newFakeDocker("json-file"))

	_, err := dockerDriver.Wait(t.Context(), operation.RunReference, operation.Outputs)

	if !errors.Is(err, errdefs.ErrNotFound) {
		t.Errorf("expected not found, got %v", err)
	}
}

func TestWaitReadsOutputs(t *testing.T) {
	testCases := []struct {
		name                string
		outputPaths         map[string]string
		outputType          byte
		callErrors          map[string]error
		expectedOutputs     map[string]string
		expectedLostOutputs []string
	}{
		{
			name:            "a file",
			outputPaths:     map[string]string{"url": "/cnab/app/outputs/url"},
			outputType:      tar.TypeReg,
			expectedOutputs: map[string]string{"url": "postgres://db"},
		},
		{
			name: "a file with two names",
			outputPaths: map[string]string{
				"url":     "/cnab/app/outputs/url",
				"address": "/cnab/app/outputs/../outputs/url",
			},
			outputType: tar.TypeReg,
			expectedOutputs: map[string]string{
				"url":     "postgres://db",
				"address": "postgres://db",
			},
		},
		{
			name:                "a link",
			outputPaths:         map[string]string{"url": "/cnab/app/outputs/url"},
			outputType:          tar.TypeSymlink,
			expectedLostOutputs: []string{"url"},
		},
		{
			name:        "a directory that is not there",
			outputPaths: map[string]string{"url": "/cnab/app/outputs/url"},
			outputType:  tar.TypeReg,
			callErrors: map[string]error{
				"CopyFromContainer": errdefs.Errorf(errdefs.ErrNotFound, "no such path"),
			},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			dockerEngine := newFakeDocker("json-file")
			dockerEngine.outputType = testCase.outputType
			if testCase.callErrors != nil {
				dockerEngine.callErrors = testCase.callErrors
			}
			operation := newOperation(drivertest.SucceedImage + imageDigest)
			operation.Outputs = testCase.outputPaths
			dockerDriver := docker.New(target.Endpoint{}, dockerEngine)
			if err := dockerDriver.Start(t.Context(), operation); err != nil {
				t.Fatal(err)
			}

			exit, err := dockerDriver.Wait(t.Context(), operation.RunReference, operation.Outputs)
			if err != nil {
				t.Fatal(err)
			}

			if len(exit.Outputs) != len(testCase.expectedOutputs) {
				t.Errorf("expected the outputs %q, got %q", testCase.expectedOutputs, exit.Outputs)
			}
			for outputName, expectedValue := range testCase.expectedOutputs {
				if string(exit.Outputs[outputName]) != expectedValue {
					t.Errorf("expected the output %s %q, got %q", outputName, expectedValue, exit.Outputs[outputName])
				}
			}
			if !slices.Equal(exit.LostOutputs, testCase.expectedLostOutputs) {
				t.Errorf("expected %q lost, got %q", testCase.expectedLostOutputs, exit.LostOutputs)
			}
		})
	}
}

// Nobody stops a run that a killed nemo left: a ^C while its end is read is an
// error, and the next command reads it.
func TestCancelReadingExitedRun(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	dockerEngine := newFakeDocker("none")
	dockerDriver := docker.New(target.Endpoint{}, dockerEngine)
	operation := newOperation(drivertest.SucceedImage + imageDigest)
	if err := dockerDriver.Start(t.Context(), operation); err != nil {
		t.Fatal(err)
	}
	nemoRunner := runner.Runner{
		Driver: dockerDriver,
		Events: bus.New(event.Discard, operation.Stack, "up", time.Now),
	}

	dockerEngine.beforeCalls["CopyFromContainer"] = cancel
	_, err := nemoRunner.ReadResult(ctx, operation.RunReference, operation.Outputs, false)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected canceled, got %v", err)
	}

	delete(dockerEngine.beforeCalls, "CopyFromContainer")
	result, err := nemoRunner.ReadResult(t.Context(), operation.RunReference, operation.Outputs, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != records.Succeeded || string(result.Outputs["url"]) != "postgres://db" {
		t.Errorf("expected a success with its output, got %+v", result)
	}
}

// A nemo that is killed between the creation and the start of a container leaves
// one that Docker says has exited with code 0. It is no success.
func TestContainerThatNeverStarted(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	dockerEngine := newFakeDocker("local")
	dockerEngine.beforeCalls["CopyToContainer"] = cancel
	dockerDriver := docker.New(target.Endpoint{}, dockerEngine)
	operation := newOperation(drivertest.SucceedImage + imageDigest)
	if err := dockerDriver.Start(ctx, operation); err == nil {
		t.Fatal("expected an error from the canceled start, got none")
	}
	createdContainer := getOnlyContainer(t, dockerEngine)
	createdContainer.createdAt = createdContainer.createdAt.Add(-2 * time.Minute)

	runObjects, err := dockerDriver.List(t.Context(), operation.Stack, operation.Target)
	if err != nil {
		t.Fatal(err)
	}
	if len(runObjects) != 1 || runObjects[0].State != driver.StateExited || !runObjects[0].EndedAt.IsZero() {
		t.Errorf("expected one run object that exited at no time, got %+v", runObjects)
	}

	exit, err := dockerDriver.Wait(t.Context(), operation.RunReference, operation.Outputs)
	if err != nil {
		t.Fatal(err)
	}
	if !exit.NeverStarted || exit.Code == 0 || len(exit.LostOutputs) > 0 {
		t.Errorf("expected an installer that never started, got %+v", exit)
	}

	if err := dockerDriver.Remove(t.Context(), operation.RunReference); err != nil {
		t.Fatal(err)
	}
	if len(dockerEngine.containers) > 0 {
		t.Errorf("expected no container, got %d", len(dockerEngine.containers))
	}
}

// Two nemos whose records are in two places share no lock. While one of them
// copies the files into its container, the other one must not take the run for one
// that never started: it would record it, and remove the container.
func TestListContainerThatIsNotStartedYet(t *testing.T) {
	dockerEngine := newFakeDocker("local")
	operation := newOperation(drivertest.SucceedImage + imageDigest)
	var runObjects []driver.RunObject
	var listError error
	dockerEngine.beforeCalls["CopyToContainer"] = func() {
		otherDriver := docker.New(target.Endpoint{}, dockerEngine)
		runObjects, listError = otherDriver.List(t.Context(), operation.Stack, operation.Target)
	}

	if err := docker.New(target.Endpoint{}, dockerEngine).Start(t.Context(), operation); err != nil {
		t.Fatal(err)
	}

	if listError != nil {
		t.Fatal(listError)
	}
	if len(runObjects) != 1 || runObjects[0].State != driver.StateRunning {
		t.Errorf("expected one run object that is going to run, got %+v", runObjects)
	}
}

// A person can type the command as it is, on the machine that nemo runs on.
func TestListStopCommand(t *testing.T) {
	operation := newOperation(drivertest.SucceedImage + imageDigest)
	testCases := []struct {
		name            string
		endpoint        target.Endpoint
		expectedCommand string
	}{
		{
			name:            "local Docker",
			expectedCommand: "docker stop " + operation.RunObjectName(),
		},
		{
			name:            "context",
			endpoint:        target.Endpoint{Context: "staging"},
			expectedCommand: "docker --context staging stop " + operation.RunObjectName(),
		},
		{
			name:            "host",
			endpoint:        target.Endpoint{Host: "tcp://vm1:2376"},
			expectedCommand: "docker --host tcp://vm1:2376 stop " + operation.RunObjectName(),
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			dockerDriver := docker.New(testCase.endpoint, newFakeDocker("local"))
			if err := dockerDriver.Start(t.Context(), operation); err != nil {
				t.Fatal(err)
			}

			runObjects, err := dockerDriver.List(t.Context(), operation.Stack, operation.Target)
			if err != nil {
				t.Fatal(err)
			}

			if len(runObjects) != 1 || runObjects[0].StopCommand != testCase.expectedCommand {
				t.Errorf("expected %q, got %+v", testCase.expectedCommand, runObjects)
			}
		})
	}
}
