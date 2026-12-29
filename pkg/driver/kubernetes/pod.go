package kubernetes

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"

	"github.com/sntns/nemo/pkg/driver"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/event"
	"github.com/sntns/nemo/pkg/labels"
)

// maxPrepareLogSize is the maximum number of bytes read in the log of gill
// prepare.
const maxPrepareLogSize = 4 << 10

// imagePullFailures has the reasons of a container that waits because its image
// cannot be pulled.
var imagePullFailures = []string{"ErrImagePull", "ImagePullBackOff", "InvalidImageName"}

// errPodGone means that the run has ended and that its pod is gone. The
// installer may have run.
var errPodGone = errors.New("the pod of the installer no longer exists, and its outputs are lost")

// notStartedError means that the installer has not run. The caller must remove the
// Job, because the cluster may still try to start the pod: a node pulls an image
// again after an error.
type notStartedError struct {
	reason string
}

func (e *notStartedError) Error() string {
	return e.reason
}

// waitForPod waits until the pod of a run is not pending any more. While it
// waits, it emits the reason why the cluster has no place for the pod.
//
// The error is a notStartedError if an image cannot be pulled, if gill prepare
// failed, or if a Secret will never exist. It is errPodGone if the run has ended
// and its pod is gone.
func (d *Driver) waitForPod(ctx context.Context, kubernetesClient kubernetes.Interface, job batchv1.Job, runReference driver.RunReference, events event.Sink) (corev1.Pod, error) {
	waitStep := event.Event{
		RunID:    runReference.RunID,
		Action:   event.ActionWait,
		Resource: "job:" + job.Name,
	}
	endWaitStep := func(error) {}

	// One of the two is set at the end of the poll.
	var startedPod corev1.Pod
	var podError error

	hasAllSecrets := false
	err := pollCluster(ctx, d.pollInterval, func() (bool, error) {
		// The pod of a former Job of the same name may still be there, so
		// select the pod by the run too.
		pods, err := kubernetesClient.CoreV1().Pods(d.settings.Namespace).List(ctx, metav1.ListOptions{
			LabelSelector: "job-name=" + job.Name + "," + labels.Run + "=" + runReference.RunID,
		})
		if err != nil {
			return false, err
		}

		pendingReason := ""
		for _, pod := range pods.Items {
			// The node cannot pull an image
			for _, containerStatus := range slices.Concat(pod.Status.InitContainerStatuses, pod.Status.ContainerStatuses) {
				waiting := containerStatus.State.Waiting
				if waiting != nil && slices.Contains(imagePullFailures, waiting.Reason) {
					podError = &notStartedError{
						reason: fmt.Sprintf("the cluster cannot pull image %s: %s", containerStatus.Image, waiting.Message),
					}
					return true, nil
				}
			}

			// gill prepare failed
			for _, containerStatus := range pod.Status.InitContainerStatuses {
				terminated := containerStatus.State.Terminated
				if containerStatus.Name == prepareContainerName && terminated != nil && terminated.ExitCode != 0 {
					podError = &notStartedError{
						reason: "the container that prepares the installer failed: " + d.readPrepareLog(ctx, pod.Name),
					}
					return true, nil
				}
			}

			// The installer has started
			if pod.Status.Phase != corev1.PodPending {
				startedPod = pod
				return true, nil
			}

			// The cluster has no place for the pod yet
			for _, condition := range pod.Status.Conditions {
				if condition.Type == corev1.PodScheduled && condition.Status == corev1.ConditionFalse {
					pendingReason = condition.Message
				}
			}
		}

		// The pod does not exist yet, or it is gone
		hasJobEnded := false
		if len(pods.Items) == 0 {
			currentJob, err := kubernetesClient.BatchV1().Jobs(d.settings.Namespace).Get(ctx, job.Name, metav1.GetOptions{})
			if err != nil {
				if apierrors.IsNotFound(err) {
					podError = errdefs.Errorf(errdefs.ErrNotFound, "job %s no longer exists", job.Name)
					return true, nil
				}
				return false, err
			}
			hasJobEnded = findEndCondition(*currentJob) != nil
		}

		// The pod waited, or still waits, for a Secret that will never exist: the
		// nemo that created the Job was stopped or killed before this Secret
		mustHaveAllSecrets := hasJobEnded || time.Since(job.CreationTimestamp.Time) > startTimeout
		if mustHaveAllSecrets && !hasAllSecrets {
			missingSecretName, err := d.findMissingSecret(ctx, kubernetesClient, job)
			if err != nil {
				return false, err
			}
			if missingSecretName != "" {
				podError = &notStartedError{
					reason: fmt.Sprintf("the cluster did not receive all the inputs of the installer: secret %s does not exist", missingSecretName),
				}
				return true, nil
			}
			hasAllSecrets = true
		}

		// Nobody saw the pod, and the installer may have run
		if hasJobEnded {
			podError = errPodGone
			return true, nil
		}

		// It is the same step with another text, so the former one is not ended.
		// The text is empty once the pod has a place.
		if pendingReason != waitStep.Text {
			waitStep.Text = pendingReason
			endWaitStep = event.StartStep(events, waitStep)
		}
		return false, nil
	})
	if err == nil {
		err = podError
	}
	endWaitStep(err)
	if err != nil {
		return corev1.Pod{}, err
	}
	return startedPod, nil
}

// readPrepareLog returns the start of the log of gill prepare. If the log
// cannot be read, it returns the text of the error.
func (d *Driver) readPrepareLog(ctx context.Context, podName string) string {
	prepareLog, err := d.podLogOpener(ctx, d.settings.Namespace, podName, &corev1.PodLogOptions{
		Container: prepareContainerName,
	})
	if err != nil {
		return err.Error()
	}
	defer prepareLog.Close()
	prepareLines, err := io.ReadAll(io.LimitReader(prepareLog, maxPrepareLogSize))
	if err != nil {
		return strings.TrimSpace(string(prepareLines) + "\n" + err.Error())
	}
	return strings.TrimSpace(string(prepareLines))
}

// hasInstallerEnded reports whether the installer of a run has ended, even if the cluster
// has not written the end of its Job yet.
func (d *Driver) hasInstallerEnded(ctx context.Context, kubernetesClient kubernetes.Interface, jobName, runID string) (bool, error) {
	pods, err := kubernetesClient.CoreV1().Pods(d.settings.Namespace).List(ctx, metav1.ListOptions{
		LabelSelector: "job-name=" + jobName + "," + labels.Run + "=" + runID,
	})
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(pods.Items, func(pod corev1.Pod) bool {
		_, hasEnded := getInstallerExit(pod)
		return hasEnded
	}), nil
}

// waitForInstallerExit waits for the end of the installer's container.
func (d *Driver) waitForInstallerExit(ctx context.Context, kubernetesClient kubernetes.Interface, podName string, interval time.Duration) (driver.Exit, error) {
	var installerExit driver.Exit
	err := pollCluster(ctx, interval, func() (bool, error) {
		pod, err := kubernetesClient.CoreV1().Pods(d.settings.Namespace).Get(ctx, podName, metav1.GetOptions{})
		if err != nil {
			if apierrors.IsNotFound(err) {
				installerExit = driver.Exit{
					Code:    -1,
					Message: "the pod of the installer no longer exists",
				}
				return true, nil
			}
			return false, err
		}
		exit, hasEnded := getInstallerExit(*pod)
		installerExit = exit
		return hasEnded, nil
	})
	if err != nil {
		return driver.Exit{}, err
	}
	return installerExit, nil
}

// getInstallerExit returns how the installer of a pod ended, and whether it has
// ended.
func getInstallerExit(pod corev1.Pod) (driver.Exit, bool) {
	for _, containerStatus := range pod.Status.ContainerStatuses {
		terminated := containerStatus.State.Terminated
		if containerStatus.Name != installerContainerName || terminated == nil {
			continue
		}
		exit := driver.Exit{Code: int(terminated.ExitCode)}
		if exit.Code != 0 {
			exit.Message = fmt.Sprintf("the installer exited with code %d", exit.Code)
			// The reason Error adds nothing to the code. A reason such as
			// OOMKilled does.
			if terminated.Reason != "" && terminated.Reason != "Error" {
				exit.Message += ": " + terminated.Reason
			}
		}
		return exit, true
	}
	// When a node evicts a pod, the pod has no status for its containers.
	if pod.Status.Phase == corev1.PodFailed {
		return driver.Exit{
			Code:    -1,
			Message: "the pod of the installer failed: " + pod.Status.Reason,
		}, true
	}
	return driver.Exit{}, false
}
