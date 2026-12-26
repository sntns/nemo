package kubernetes

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/sntns/nemo/next/pkg/contract"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/event"
)

// Wait reads the outputs in the log, then waits for the end of the installer.
// The order matters: when a Job was stopped, the cluster deletes its pod and
// its log as soon as the pod ends.
func (d *Driver) Wait(ctx context.Context, runReference driver.RunReference, outputPaths map[string]string) (driver.Exit, error) {
	kubernetesClient, err := d.connect()
	if err != nil {
		return driver.Exit{}, err
	}
	job, err := d.findJob(ctx, kubernetesClient, runReference)
	if err != nil {
		return driver.Exit{}, err
	}

	outputNames := slices.Sorted(maps.Keys(outputPaths))
	pod, err := d.waitForPod(ctx, kubernetesClient, job, runReference, d.events)
	if err != nil {
		var notStarted *notStartedError
		if errors.As(err, &notStarted) {
			return driver.Exit{
				Code:         -1,
				Message:      err.Error(),
				NeverStarted: true,
			}, nil
		}
		if errors.Is(err, errPodGone) {
			return driver.Exit{
				Code:        -1,
				Message:     err.Error(),
				LostOutputs: outputNames,
			}, nil
		}
		return driver.Exit{}, err
	}

	// The driver that started the run has kept its key, which opens the sealed
	// outputs, because its account may not be allowed to read Secrets. Another
	// driver reads the key in the first Secret.
	var runKey []byte
	var runKeyError error
	secretName := formatSecretName(job.Name, runReference.RunID, 0)
	storedKey, ok := d.runKeys.Load(secretName)
	if ok {
		runKey = storedKey.([]byte)
	} else {
		runKeyError = pollCluster(ctx, d.pollInterval, func() (bool, error) {
			secret, err := kubernetesClient.CoreV1().Secrets(d.settings.Namespace).Get(ctx, secretName, metav1.GetOptions{})
			if err != nil {
				return false, err
			}
			runKey = secret.Data[contract.RunKeyEntry]
			return true, nil
		})
	}

	// Without the key or the log, the outputs are lost, but the run still has
	// an exit.
	outputReader := contract.NewOutputReader(runKey, runReference.RunID)
	follower := d.newLogFollower(kubernetesClient, pod.Name)
	var logError error
	for !outputReader.IsComplete() {
		line, isEnd, err := follower.ReadLine(ctx)
		if err != nil {
			logError = err
			break
		}
		if isEnd {
			break
		}
		outputReader.AddLine(line)
	}
	follower.Close()
	if err := ctx.Err(); err != nil {
		return driver.Exit{}, err
	}
	readError := errors.Join(runKeyError, logError)
	if isAccessDenied(readError) {
		// The outputs are not lost: an account that has the right can read them
		// later.
		return driver.Exit{}, fmt.Errorf("reading the outputs of the installer: %w", readError)
	}

	exit, err := d.waitForInstallerExit(ctx, kubernetesClient, pod.Name, d.pollInterval)
	if err != nil {
		return driver.Exit{}, err
	}
	exit.Outputs, exit.LostOutputs = outputReader.CollectOutputs(outputNames)
	if readError != nil && len(exit.LostOutputs) > 0 {
		d.events.Emit(event.Event{
			Kind:  event.Warning,
			RunID: runReference.RunID,
			Text:  "could not read the outputs of the installer: " + readError.Error(),
		})
	}
	return exit, nil
}
