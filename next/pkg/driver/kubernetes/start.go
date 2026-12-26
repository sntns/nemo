package kubernetes

import (
	"context"
	"fmt"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/sntns/nemo/next/pkg/contract"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
)

// Start creates the Job, then the Secrets that its pod waits for.
func (d *Driver) Start(ctx context.Context, operation driver.Operation) error {
	job, secrets, err := d.newJobAndSecrets(operation)
	if err != nil {
		return err
	}
	kubernetesClient, err := d.connect()
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	createdJob, err := kubernetesClient.BatchV1().Jobs(d.settings.Namespace).Create(ctx, job, metav1.CreateOptions{})
	if err != nil {
		if apierrors.IsAlreadyExists(err) {
			return errdefs.Errorf(errdefs.ErrAlreadyExists, "another run of %s is still in the cluster, in job %s: wait until it ends, or stop it with: %s", operation.Installation, job.Name, d.formatStopCommand(job.Name))
		}
		return fmt.Errorf("creating the Job of the installer: %w", err)
	}
	firstSecret := secrets[0]
	d.runKeys.Store(firstSecret.Name, firstSecret.Data[contract.RunKeyEntry])

	endStartStep := event.StartStep(d.events, event.Event{
		RunID:    operation.RunID,
		Action:   event.ActionStart,
		Resource: "job:" + createdJob.Name,
	})
	for _, secret := range secrets {
		secret.OwnerReferences = []metav1.OwnerReference{
			{
				APIVersion:         "batch/v1",
				Kind:               "Job",
				Name:               createdJob.Name,
				UID:                createdJob.UID,
				Controller:         new(true),
				BlockOwnerDeletion: new(true),
			},
		}
		err := pollCluster(ctx, d.pollInterval, func() (bool, error) {
			_, err := kubernetesClient.CoreV1().Secrets(d.settings.Namespace).Create(ctx, secret, metav1.CreateOptions{})
			if err != nil {
				// Only this run uses this name, so an earlier request created
				// the Secret and its answer was lost.
				if apierrors.IsAlreadyExists(err) {
					return true, nil
				}
				return false, err
			}
			return true, nil
		})
		if err != nil {
			if isTransientError(err) {
				// ctx ended, and the answer of the cluster may be lost: it may have
				// all the Secrets, and the installer may run. Wait tells whether it
				// does.
				endStartStep(nil)
				return nil
			}
			err = fmt.Errorf("creating the inputs of the installer: %w", err)
			endStartStep(err)
			return err
		}
	}
	endStartStep(nil)
	return nil
}
