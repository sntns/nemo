package compose

import (
	"io"
	"strings"
	"testing"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"

	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/installer/compose/convert"
)

func TestIsConditionReached(t *testing.T) {
	running := &container.State{Status: container.StateRunning, Running: true}
	restarting := &container.State{Status: container.StateRestarting, Running: true, Restarting: true}
	neverStarted := &container.State{Status: container.StateCreated}
	newCheckedState := func(health container.HealthStatus) *container.State {
		return &container.State{
			Status:  container.StateRunning,
			Running: true,
			Health: &container.Health{
				Status: health,
				Log:    []*container.HealthcheckResult{{Output: "refused\n"}},
			},
		}
	}
	newExitedState := func(exitCode int) *container.State {
		return &container.State{Status: container.StateExited, ExitCode: exitCode}
	}

	testCases := map[string]struct {
		state         *container.State
		condition     convert.Condition
		expected      bool
		expectedError string
	}{
		"running is started": {
			state:     running,
			condition: convert.Running,
			expected:  true,
		},
		"restarting is not started": {
			state:     restarting,
			condition: convert.Running,
			expected:  false,
		},
		"running without a healthcheck is healthy": {
			state:     running,
			condition: convert.Healthy,
			expected:  true,
		},
		"starting is not healthy": {
			state:     newCheckedState(container.Starting),
			condition: convert.Healthy,
			expected:  false,
		},
		"unhealthy never is healthy": {
			state:         newCheckedState(container.Unhealthy),
			condition:     convert.Healthy,
			expectedError: "unhealthy: refused",
		},
		"starting, with the healthcheck of the image, is not running": {
			state:     newCheckedState(container.Starting),
			condition: convert.Running,
			expected:  false,
		},
		"healthy, with the healthcheck of the image, is running": {
			state:     newCheckedState(container.Healthy),
			condition: convert.Running,
			expected:  true,
		},
		"unhealthy, with the healthcheck of the image, never is running": {
			state:         newCheckedState(container.Unhealthy),
			condition:     convert.Running,
			expectedError: "unhealthy: refused",
		},
		"running is not completed": {
			state:     running,
			condition: convert.Completed,
			expected:  false,
		},
		"exited with 0 is completed": {
			state:     newExitedState(0),
			condition: convert.Completed,
			expected:  true,
		},
		"exited with 1 never is completed": {
			state:         newExitedState(1),
			condition:     convert.Completed,
			expectedError: "exited with code 1",
		},
		"exited with 0 never is started": {
			state:         newExitedState(0),
			condition:     convert.Running,
			expectedError: "exited with code 0",
		},
		"never started": {
			state:         neverStarted,
			condition:     convert.Running,
			expectedError: "the container did not start",
		},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			reached, err := isConditionReached(testCase.state, testCase.condition)
			errorText := ""
			if err != nil {
				errorText = err.Error()
			}
			if reached != testCase.expected || errorText != testCase.expectedError {
				t.Errorf("expected %t and the error %q, got %t and %q", testCase.expected, testCase.expectedError, reached, errorText)
			}
		})
	}
}

// Why a container ended is the last line of its stderr, else of its stdout.
func TestReadLastLogLine(t *testing.T) {
	newFrame := func(stream stdcopy.StdType, text string) string {
		header := []byte{byte(stream), 0, 0, 0, 0, 0, 0, byte(len(text))}
		return string(header) + text
	}
	testCases := map[string]struct {
		logs     string
		tty      bool
		expected string
	}{
		"stderr": {
			logs:     newFrame(stdcopy.Stderr, "opening\nno space left\n\n") + newFrame(stdcopy.Stdout, "starting\n"),
			expected: "no space left",
		},
		"stdout alone": {
			logs:     newFrame(stdcopy.Stderr, "") + newFrame(stdcopy.Stdout, "starting\r\nno such table\r\n"),
			expected: "no such table",
		},
		"a terminal": {
			logs:     "hello\r\nbye\r\n",
			tty:      true,
			expected: "bye",
		},
		"nothing": {
			logs:     newFrame(stdcopy.Stderr, "") + newFrame(stdcopy.Stdout, ""),
			expected: "",
		},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			dockerEngine := &fakeDocker{logs: io.NopCloser(strings.NewReader(testCase.logs))}
			deployer := newDeployer(dockerEngine, event.Discard)
			failedContainer := container.InspectResponse{
				ID:     "0000000000000000000000000000old0",
				Config: &container.Config{Tty: testCase.tty},
			}
			if lastLine := deployer.readLastLogLine(t.Context(), failedContainer); lastLine != testCase.expected {
				t.Errorf("expected %q, got %q", testCase.expected, lastLine)
			}
		})
	}

	t.Run("a Docker that keeps no logs", func(t *testing.T) {
		deployer := newDeployer(&fakeDocker{}, event.Discard)
		failedContainer := container.InspectResponse{Config: &container.Config{}}
		if lastLine := deployer.readLastLogLine(t.Context(), failedContainer); lastLine != "" {
			t.Errorf("expected no line, got %q", lastLine)
		}
	})
}
