package kubernetes

import (
	"context"
	"fmt"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
)

// stopPatch sets the deadline of a Job to one second after its start, which has
// passed. The cluster then stops the pod, with its grace period, and keeps the
// Job as failed.
const stopPatch = `{"spec":{"activeDeadlineSeconds":1}}`

// Stop patches the Job and waits for its end. The installer still prints its
// outputs, and a Wait that began before Stop reads them. If the cluster refuses
// the patch, Stop emits a warning once. Then it sends the patch again at each poll,
// because the installer still runs.
func (d *Driver) Stop(ctx context.Context, runReference driver.RunReference) (bool, error) {
	// The cluster takes a few polls more than the grace period to see the patch and
	// to write the end of the Job.
	stopTimeout := time.Duration(d.settings.GracePeriod) + 10*d.pollInterval
	ctx, cancel := context.WithTimeoutCause(ctx, stopTimeout, driver.ErrStopTimeout)
	defer cancel()

	kubernetesClient, err := d.connect()
	if err != nil {
		return false, err
	}
	job, err := d.findJob(ctx, kubernetesClient, runReference)
	if err != nil {
		if errdefs.IsNotFound(err) {
			return false, nil
		}
		return false, err
	}
	if findEndCondition(job) != nil {
		return false, nil
	}

	jobs := kubernetesClient.BatchV1().Jobs(d.settings.Namespace)
	isPatched := false
	hasWarned := false
	var endCondition *batchv1.JobCondition
	err = pollCluster(ctx, d.pollInterval, func() (bool, error) {
		if !isPatched {
			_, err := jobs.Patch(ctx, job.Name, types.MergePatchType, []byte(stopPatch), metav1.PatchOptions{})
			if err != nil {
				if apierrors.IsNotFound(err) {
					return true, nil
				}
				if !hasWarned {
					d.events.Emit(event.Event{
						Kind:  event.Warning,
						RunID: runReference.RunID,
						Text:  "could not stop the installer: " + err.Error(),
					})
					hasWarned = true
				}
			}
			isPatched = err == nil
		}

		currentJob, err := jobs.Get(ctx, job.Name, metav1.GetOptions{})
		if err != nil {
			if apierrors.IsNotFound(err) {
				return true, nil
			}
			return false, err
		}
		endCondition = findEndCondition(*currentJob)
		return endCondition != nil, nil
	})
	if err != nil {
		return true, fmt.Errorf("stopping the installer: %w", err)
	}
	if endCondition != nil && endCondition.Type == batchv1.JobComplete {
		// The installer had ended by itself before the patch: the cluster writes the
		// end of a Job after that of its pod.
		return false, nil
	}
	return true, nil
}
