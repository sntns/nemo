package recovery

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/event"
)

const (
	minInstallerRetryDelay = 100 * time.Millisecond
	maxInstallerRetryDelay = 3 * time.Second
)

var errInstallerRunning = errors.New("still running")

// WaitForRunningInstallers waits until no installer of these installations runs, or
// of any installation if none is named. It returns true if an installer was
// running, even if it did not wait. After the timeout it returns no error: RecoverRuns
// finds the installer that still runs.
func (r Recoverer) WaitForRunningInstallers(ctx context.Context, installationNames []string, timeout time.Duration) (bool, error) {
	runningInstaller, err := r.findRunningInstaller(ctx, installationNames)
	if err != nil {
		return false, err
	}
	if runningInstaller == nil {
		return false, nil
	}
	if timeout <= 0 {
		return true, nil
	}

	waitStep := event.Event{
		Action:   event.ActionWait,
		Resource: "installers:" + r.Manifest.Name,
		Text:     fmt.Sprintf("the %s of %s is still running (%s), timeout %s", runningInstaller.Action, runningInstaller.Installation, runningInstaller.Name, timeout),
	}
	err = event.RunStep(r.Events, waitStep, func() error {
		timedOut := time.After(timeout)
		retryDelay := minInstallerRetryDelay
		for {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-timedOut:
				return errInstallerRunning
			case <-time.After(retryDelay):
			}
			runningInstaller, err := r.findRunningInstaller(ctx, installationNames)
			if err != nil {
				return err
			}
			if runningInstaller == nil {
				return nil
			}
			retryDelay = min(2*retryDelay, maxInstallerRetryDelay)
		}
	})
	if errors.Is(err, errInstallerRunning) {
		return true, nil
	}
	return true, err
}

// findRunningInstaller returns the oldest run object of these installations whose
// installer runs and modifies something, or nil.
func (r Recoverer) findRunningInstaller(ctx context.Context, installationNames []string) (*driver.RunObject, error) {
	runObjects, err := r.Runner.ListRunObjects(ctx, r.Manifest.Name, r.TargetID)
	if err != nil {
		return nil, err
	}
	for _, runObject := range runObjects {
		if runObject.State != driver.StateRunning || !runObject.Modifies {
			continue
		}
		if len(installationNames) == 0 || slices.Contains(installationNames, runObject.Installation) {
			return &runObject, nil
		}
	}
	return nil, nil
}
