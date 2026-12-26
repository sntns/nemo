package kubernetes

import (
	"context"
	"fmt"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/errdefs"
)

// Remove deletes the Job and returns when it is gone. The cluster stops the pod,
// with its grace period, and keeps the Job until the pod has ended. Remove waits
// even if the Job has ended by itself, because some clusters report the end of a
// Job before the end of its pod.
func (d *Driver) Remove(ctx context.Context, runReference driver.RunReference) error {
	// The cluster takes a few polls more than the grace period to stop the pod and
	// to delete the Job.
	removeTimeout := time.Duration(d.settings.GracePeriod) + 10*d.pollInterval
	ctx, cancel := context.WithTimeoutCause(ctx, removeTimeout, driver.ErrStopTimeout)
	defer cancel()

	kubernetesClient, err := d.connect()
	if err != nil {
		return err
	}
	job, err := d.findJob(ctx, kubernetesClient, runReference)
	if err != nil {
		if errdefs.IsNotFound(err) {
			return nil
		}
		return err
	}

	jobs := kubernetesClient.BatchV1().Jobs(d.settings.Namespace)
	err = jobs.Delete(ctx, job.Name, metav1.DeleteOptions{
		PropagationPolicy: new(metav1.DeletePropagationForeground),
	})
	if err != nil && !apierrors.IsNotFound(err) {
		return err
	}

	err = pollCluster(ctx, d.pollInterval, func() (bool, error) {
		currentJob, err := jobs.Get(ctx, job.Name, metav1.GetOptions{})
		if err != nil {
			if apierrors.IsNotFound(err) {
				return true, nil
			}
			return false, err
		}
		// Another nemo may have started the next run, whose Job has the same name.
		return currentJob.UID != job.UID, nil
	})
	if err != nil {
		return fmt.Errorf("job %s is still being deleted: %w", job.Name, err)
	}
	return nil
}
