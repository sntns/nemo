package kubernetes

import (
	"context"
	"slices"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/target"
)

// List returns the Jobs of the runs of a stack, sorted by name.
func (d *Driver) List(ctx context.Context, stackName string, targetIdentity target.Identity) ([]driver.RunObject, error) {
	kubernetesClient, err := d.connect()
	if err != nil {
		return nil, err
	}
	jobs, err := kubernetesClient.BatchV1().Jobs(d.settings.Namespace).List(ctx, metav1.ListOptions{
		LabelSelector: strings.Join([]string{
			labels.RunStack + "=" + stackName,
			labels.RunTarget + "=" + labels.HashValue(targetIdentity.String()),
		}, ","),
	})
	if err != nil {
		return nil, err
	}

	runObjects := []driver.RunObject{}
	for _, job := range jobs.Items {
		runObject := driver.RunObject{
			RunReference: driver.RunReference{
				Stack:        stackName,
				Installation: job.Labels[labels.Installation],
				RunID:        job.Labels[labels.Run],
				Target:       targetIdentity,
			},
			Action:        job.Labels[labels.RunAction],
			Modifies:      job.Labels[labels.RunModifies] == "true",
			PreviousRunID: job.Labels[labels.RunPrevious],
			State:         driver.StateRunning,
			Name:          job.Name,
			StopCommand:   d.formatStopCommand(job.Name),
			CreatedAt:     job.CreationTimestamp.Time,
		}

		endCondition := findEndCondition(job)
		if endCondition != nil {
			runObject.State = driver.StateExited
			runObject.EndedAt = endCondition.LastTransitionTime.Time
		}
		if endCondition == nil && time.Since(job.CreationTimestamp.Time) > startTimeout {
			// The nemo that created the Job may have been killed before it created
			// all the Secrets. The pod waits for them until the deadline of the
			// Job, and its installer never starts.
			missingSecretName, err := d.findMissingSecret(ctx, kubernetesClient, job)
			if err != nil {
				return nil, err
			}
			if missingSecretName != "" {
				runObject.State = driver.StateExited
			}
		}
		runObjects = append(runObjects, runObject)
	}
	slices.SortFunc(runObjects, func(a, b driver.RunObject) int {
		return strings.Compare(a.Name, b.Name)
	})
	return runObjects, nil
}

// formatStopCommand returns the command that the user can type to do what Stop
// does.
func (d *Driver) formatStopCommand(jobName string) string {
	kubectlCommand := "kubectl"
	if d.settings.Context != "" {
		kubectlCommand += " --context " + d.settings.Context
	}
	return kubectlCommand + " --namespace " + d.settings.Namespace + " patch job " + jobName + " --patch '" + stopPatch + "'"
}
