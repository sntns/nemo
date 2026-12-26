package kubesim

import (
	"context"
	"maps"
	"slices"
	"testing"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/watch"
	k8stesting "k8s.io/client-go/testing"
)

// watchJobs is the controller of the Jobs. It starts the pod of a new Job, stops
// the pod of a Job whose deadline becomes 1 second, and cleans up after a deleted
// Job.
func (c *Cluster) watchJobs(ctx context.Context, jobWatcher watch.Interface) {
	defer jobWatcher.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case jobEvent, ok := <-jobWatcher.ResultChan():
			if !ok {
				return
			}
			job, isJob := jobEvent.Object.(*batchv1.Job)
			if !isJob {
				continue
			}
			if jobEvent.Type == watch.Deleted {
				c.deletePodAndSecrets(ctx, job)
				continue
			}

			c.mu.Lock()
			currentRun, hasPod := c.podRuns[job.Namespace+"/"+job.Name]
			c.mu.Unlock()
			if !hasPod {
				c.startPod(ctx, job.DeepCopy())
				continue
			}
			deadline := job.Spec.ActiveDeadlineSeconds
			if deadline != nil && *deadline <= 1 {
				c.stopPod(currentRun)
			}
		}
	}
}

// startPod creates the pod of a Job, and runs it.
func (c *Cluster) startPod(ctx context.Context, job *batchv1.Job) {
	labels := map[string]string{
		"job-name":                     job.Name,
		"batch.kubernetes.io/job-name": job.Name,
	}
	maps.Copy(labels, job.Spec.Template.Labels)
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      job.Name + "-" + newRandomID()[:5],
			Namespace: job.Namespace,
			Labels:    labels,
			OwnerReferences: []metav1.OwnerReference{
				{
					APIVersion: "batch/v1",
					Kind:       "Job",
					Name:       job.Name,
					UID:        job.UID,
				},
			},
		},
		Spec:   job.Spec.Template.Spec,
		Status: corev1.PodStatus{Phase: corev1.PodPending},
	}
	createdPod, err := c.Client.CoreV1().Pods(job.Namespace).Create(ctx, pod, metav1.CreateOptions{})
	if err != nil {
		return
	}

	newRun := &podRun{
		stopRequested: make(chan struct{}),
		killed:        make(chan struct{}),
		ended:         make(chan struct{}),
	}
	prepareLog := &containerLog{changeSignal: make(chan struct{})}
	installerLog := &containerLog{changeSignal: make(chan struct{})}
	c.mu.Lock()
	c.podRuns[job.Namespace+"/"+job.Name] = newRun
	c.containerLogs[job.Namespace+"/"+createdPod.Name+"/prepare"] = prepareLog
	c.containerLogs[job.Namespace+"/"+createdPod.Name+"/installer"] = installerLog
	c.mu.Unlock()
	go c.runPod(ctx, job, createdPod, newRun, prepareLog, installerLog)
}

// finishJob writes the end of a Job in its status.
func (c *Cluster) finishJob(ctx context.Context, job *batchv1.Job, isSuccessful bool) {
	jobs := c.Client.BatchV1().Jobs(job.Namespace)
	currentJob, err := jobs.Get(ctx, job.Name, metav1.GetOptions{})
	if err != nil {
		return
	}
	condition := batchv1.JobCondition{
		Status:             corev1.ConditionTrue,
		LastTransitionTime: metav1.Now(),
	}
	if isSuccessful {
		condition.Type = batchv1.JobComplete
		currentJob.Status.Succeeded = 1
	} else {
		condition.Type = batchv1.JobFailed
		currentJob.Status.Failed = 1
	}
	currentJob.Status.Conditions = append(currentJob.Status.Conditions, condition)
	_, _ = jobs.UpdateStatus(ctx, currentJob, metav1.UpdateOptions{})
}

// deleteJobInForeground stops the pod of a Job, and deletes the Job when the pod has
// ended. It returns false if no pod runs: the clientset then deletes the Job itself.
func (c *Cluster) deleteJobInForeground(deletion k8stesting.DeleteActionImpl) bool {
	c.mu.Lock()
	currentRun, hasPod := c.podRuns[deletion.Namespace+"/"+deletion.Name]
	c.mu.Unlock()
	if !hasPod || isClosed(currentRun.ended) {
		return false
	}

	c.stopPod(currentRun)
	go func() {
		<-currentRun.ended
		_ = c.Client.Tracker().Delete(deletion.Resource, deletion.Namespace, deletion.Name)
	}()
	return true
}

// deletePodAndSecrets deletes what a deleted Job owned. If its pod still runs, it
// only stops the pod: runPod deletes a stopped pod after its end.
func (c *Cluster) deletePodAndSecrets(ctx context.Context, job *batchv1.Job) {
	podRunKey := job.Namespace + "/" + job.Name
	c.mu.Lock()
	currentRun, hasPod := c.podRuns[podRunKey]
	delete(c.podRuns, podRunKey)
	c.mu.Unlock()

	if hasPod && !isClosed(currentRun.ended) {
		c.stopPod(currentRun)
	} else {
		pods, _ := c.Client.CoreV1().Pods(job.Namespace).List(ctx, metav1.ListOptions{LabelSelector: "job-name=" + job.Name})
		for _, pod := range pods.Items {
			if isOwnedBy(pod.OwnerReferences, job) {
				_ = c.Client.CoreV1().Pods(job.Namespace).Delete(ctx, pod.Name, metav1.DeleteOptions{})
			}
		}
	}

	secrets, _ := c.Client.CoreV1().Secrets(job.Namespace).List(ctx, metav1.ListOptions{})
	for _, secret := range secrets.Items {
		if isOwnedBy(secret.OwnerReferences, job) {
			_ = c.Client.CoreV1().Secrets(job.Namespace).Delete(ctx, secret.Name, metav1.DeleteOptions{})
		}
	}
}

func isOwnedBy(ownerReferences []metav1.OwnerReference, job *batchv1.Job) bool {
	return slices.ContainsFunc(ownerReferences, func(ownerReference metav1.OwnerReference) bool {
		return ownerReference.UID == job.UID
	})
}

// ExpireJob deletes a Job as the end of its TTL does.
func (c *Cluster) ExpireJob(t testing.TB, namespace, job string) {
	propagationPolicy := metav1.DeletePropagationBackground
	err := c.Client.BatchV1().Jobs(namespace).Delete(context.Background(), job, metav1.DeleteOptions{PropagationPolicy: &propagationPolicy})
	if err != nil {
		t.Fatal(err)
	}
}

// WaitForPod returns the name of the pod of a Job, once there is one.
func (c *Cluster) WaitForPod(t testing.TB, namespace, job string) string {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		pods, err := c.Client.CoreV1().Pods(namespace).List(context.Background(), metav1.ListOptions{LabelSelector: "job-name=" + job})
		if err == nil && len(pods.Items) > 0 {
			return pods.Items[0].Name
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("expected a pod for the job %s, got none", job)
	return ""
}
