package kubesim

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/sntns/nemo/pkg/contract"
)

// killedExitCode is the exit code of a process that receives SIGKILL.
const killedExitCode = 137

// podRun is the pod of a Job, from its creation to its end.
type podRun struct {
	// stopRequested is closed when the pod receives SIGTERM.
	stopRequested chan struct{}
	// killed is closed when the pod receives SIGKILL.
	killed chan struct{}
	// ended is closed when the pod has ended, or if its image cannot be pulled.
	ended chan struct{}
}

func isClosed(channel <-chan struct{}) bool {
	select {
	case <-channel:
		return true
	default:
		return false
	}
}

// stopPod sends SIGTERM to a pod, then SIGKILL after the grace period. It does
// nothing if the pod is stopping already.
func (c *Cluster) stopPod(run *podRun) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if isClosed(run.stopRequested) {
		return
	}
	close(run.stopRequested)

	gracePeriod := c.gracePeriod
	go func() {
		select {
		case <-run.ended:
		case <-time.After(gracePeriod):
			close(run.killed)
		}
	}()
}

// runPod does what a node does with a pod, until its Job has ended. It runs the
// init container, then the installer.
func (c *Cluster) runPod(ctx context.Context, job *batchv1.Job, pod *corev1.Pod, run *podRun, prepareLog, installerLog *containerLog) {
	defer close(run.ended)
	defer prepareLog.close()
	defer installerLog.close()
	pods := c.Client.CoreV1().Pods(pod.Namespace)

	// Init container
	inputs, err := c.prepareInputs(ctx, pod, run.stopRequested)
	if isClosed(run.stopRequested) {
		// A cluster deletes a pod that is stopped before its installer starts.
		_ = pods.Delete(ctx, pod.Name, metav1.DeleteOptions{})
		c.finishJob(ctx, job, false)
		return
	}
	if err != nil {
		prepareLog.writeLine(err.Error())
		pod.Status.Phase = corev1.PodFailed
		pod.Status.InitContainerStatuses = []corev1.ContainerStatus{
			{
				Name: "prepare",
				State: corev1.ContainerState{
					Terminated: &corev1.ContainerStateTerminated{ExitCode: 1},
				},
			},
		}
		_, _ = pods.UpdateStatus(ctx, pod, metav1.UpdateOptions{})
		c.finishJob(ctx, job, false)
		return
	}

	// Image of the installer
	container := pod.Spec.Containers[0]
	image, _, _ := strings.Cut(container.Image, "@")
	c.mu.Lock()
	c.preparedPods = append(c.preparedPods, PreparedPod{
		Pod:       pod.Name,
		GillImage: pod.Spec.InitContainers[0].Image,
		Secrets:   inputs.secretSizes,
		Files:     inputs.files,
	})
	program, isKnownImage := c.programs[image]
	c.mu.Unlock()
	if !isKnownImage {
		pod.Status.ContainerStatuses = []corev1.ContainerStatus{
			{
				Name:  "installer",
				Image: container.Image,
				State: corev1.ContainerState{
					Waiting: &corev1.ContainerStateWaiting{Reason: "ErrImagePull", Message: "not found"},
				},
			},
		}
		_, _ = pods.UpdateStatus(ctx, pod, metav1.UpdateOptions{})
		return
	}

	// Environment and files of the installer
	environment := map[string]string{}
	for _, variable := range container.Env {
		secretReference := variable.ValueFrom.SecretKeyRef
		secret, err := c.getSecret(pod.Namespace, secretReference.Name)
		if err != nil {
			continue
		}
		environment[variable.Name] = string(secret.Data[secretReference.Key])
	}
	mountedFiles := map[string][]byte{}
	for _, volumeMount := range container.VolumeMounts {
		if volumeMount.Name == "work" {
			mountedFiles[volumeMount.MountPath] = inputs.files[volumeMount.MountPath]
		}
	}

	// Start of the installer
	pod.Status.Phase = corev1.PodRunning
	pod.Status.InitContainerStatuses = []corev1.ContainerStatus{
		{
			Name: "prepare",
			State: corev1.ContainerState{
				Terminated: &corev1.ContainerStateTerminated{ExitCode: 0},
			},
		},
	}
	pod.Status.ContainerStatuses = []corev1.ContainerStatus{
		{
			Name:  "installer",
			Image: container.Image,
			State: corev1.ContainerState{
				Running: &corev1.ContainerStateRunning{},
			},
		},
	}
	_, _ = pods.UpdateStatus(ctx, pod, metav1.UpdateOptions{})

	process := &Process{
		Env:           environment,
		Files:         mountedFiles,
		StopRequested: run.stopRequested,
		log:           installerLog,
		writtenFiles:  map[string][]byte{},
	}
	exitCodes := make(chan int, 1)
	go func() { exitCodes <- program(ctx, process) }()

	// End of the installer
	termination := &corev1.ContainerStateTerminated{}
	select {
	case exitCode := <-exitCodes:
		c.printSealedOutputs(process, inputs.runKey)
		termination.ExitCode = int32(exitCode)
		switch exitCode {
		case 0:
			termination.Reason = "Completed"
		case killedExitCode:
			// Nobody stopped the pod: it is a lack of memory.
			termination.Reason = "OOMKilled"
		default:
			termination.Reason = "Error"
		}
	case <-run.killed:
		// gill was killed too, and printed no output.
		termination.ExitCode = killedExitCode
		termination.Reason = "Error"
	}
	installerLog.close()

	pod.Status.Phase = corev1.PodFailed
	if termination.ExitCode == 0 {
		pod.Status.Phase = corev1.PodSucceeded
	}
	pod.Status.ContainerStatuses[0].State = corev1.ContainerState{Terminated: termination}
	_, _ = pods.UpdateStatus(ctx, pod, metav1.UpdateOptions{})

	// A cluster writes the end of a Job some time after that of its pod. It still stops a Job
	// whose deadline is set in between.
	select {
	case <-ctx.Done():
		return
	case <-time.After(50 * time.Millisecond):
	}

	// A cluster deletes the pod of a Job that is stopped or deleted, and the Job has
	// failed, whatever the exit code.
	if isClosed(run.stopRequested) {
		time.Sleep(200 * time.Millisecond)
		_ = pods.Delete(ctx, pod.Name, metav1.DeleteOptions{})
		c.finishJob(ctx, job, false)
		return
	}
	c.finishJob(ctx, job, termination.ExitCode == 0)
}

// printSealedOutputs does what gill entrypoint does after the end of the
// installer: it prints the declared outputs in the log.
func (c *Cluster) printSealedOutputs(process *Process, runKey []byte) {
	outputPaths := map[string]string{}
	if err := json.Unmarshal([]byte(process.Env[contract.OutputsEnv]), &outputPaths); err != nil {
		process.PrintLine("gill entrypoint: %v", err)
		return
	}

	outputs := map[string][]byte{}
	process.mu.Lock()
	for outputName, outputPath := range outputPaths {
		content, ok := process.writtenFiles[outputPath]
		if ok {
			outputs[outputName] = content
		}
	}
	process.mu.Unlock()

	sealedLines, err := contract.SealOutputs(runKey, process.Env[contract.OutputsRunEnv], outputs)
	if err != nil {
		process.PrintLine("gill entrypoint: %v", err)
		return
	}
	// gill ends the last line of the installer, which may have no line break.
	process.log.writeLine("")
	for _, sealedLine := range sealedLines {
		process.log.writeLine(sealedLine)
	}
}
