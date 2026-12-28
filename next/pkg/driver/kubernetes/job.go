package kubernetes

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"maps"
	"path"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"

	"github.com/sntns/nemo/next/pkg/contract"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/labels"
)

const (
	prepareContainerName   = "prepare"
	installerContainerName = "installer"

	workVolumeName    = "work"
	binVolumeName     = "bin"
	outputsVolumeName = "outputs"

	inputsPath  = "/nemo/in"
	workPath    = "/nemo/work"
	binPath     = "/nemo/bin"
	outputsPath = "/cnab/app/outputs"

	// installerPath is the path of the program of an invocation image, as CNAB
	// defines it.
	installerPath = "/cnab/app/run"
	// Linux refuses an environment variable of 128 KiB or more, its name included.
	maxEnvironmentValueSize = 120 << 10
)

// startTimeout is the time that a nemo may take to create the Secrets of a Job.
// If one is still missing after it, the nemo was killed.
const startTimeout = time.Minute

var invalidNameCharacters = regexp.MustCompile(`[^a-z0-9-]+`)

// JobName returns the name of the Job of an operation. It is a DNS label, so it
// has at most 63 characters. The name of the run object may be cut to fit, so
// JobName ends with a hash of it, to keep two names different.
func JobName(operation driver.Operation) string {
	runObjectName := operation.RunObjectName()
	jobName := invalidNameCharacters.ReplaceAllString(strings.ToLower(runObjectName), "-")
	jobName = strings.Trim(jobName, "-")
	jobName = jobName[:min(len(jobName), 52)]
	jobName = strings.Trim(jobName, "-")
	return jobName + "-" + labels.HashValue(runObjectName)[:10]
}

// newJobAndSecrets returns the Job of an operation and the Secrets of its inputs.
// The first Secret has the key of the run, which seals its outputs.
func (d *Driver) newJobAndSecrets(operation driver.Operation) (*batchv1.Job, []*corev1.Secret, error) {
	jobName := JobName(operation)
	bundle, err := operation.ParseBundle()
	if err != nil {
		return nil, nil, err
	}
	bundleVersion, err := contract.ParseBundleVersion(bundle.Name, bundle.Custom)
	if err != nil {
		return nil, nil, err
	}
	isBuiltByNemo := bundleVersion != 0

	// Environment
	//
	// An access without an environment has only the socket of the target, which is
	// not in the cluster.
	if operation.Access != nil && len(operation.Access.Environment) == 0 {
		return nil, nil, errdefs.Errorf(errdefs.ErrUnsupported, "the installer runs in the cluster, where the target cannot be reached: the Docker of the target must have a tcp:// address with TLS")
	}
	environment, files, err := operation.BuildInputs(maxEnvironmentValueSize)
	if err != nil {
		return nil, nil, err
	}
	outputPaths, err := json.Marshal(operation.Outputs)
	if err != nil {
		return nil, nil, err
	}
	environment[contract.OutputsRunEnv] = operation.RunID
	environment[contract.OutputsEnv] = string(outputPaths)

	inputSecrets := &inputSecretList{
		jobName: jobName,
		runID:   operation.RunID,
	}
	runKey := make([]byte, 32)
	rand.Read(runKey)
	inputSecrets.addInput(contract.RunKeyEntry, runKey)

	installerVariables := []corev1.EnvVar{}
	for _, variableName := range slices.Sorted(maps.Keys(environment)) {
		inputChunk := inputSecrets.addInput("env."+variableName, []byte(environment[variableName]))
		installerVariables = append(installerVariables, corev1.EnvVar{
			Name: variableName,
			ValueFrom: &corev1.EnvVarSource{
				SecretKeyRef: &corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: inputChunk.Secret},
					Key:                  inputChunk.Key,
				},
			},
		})
	}

	// Files
	installerMounts := []corev1.VolumeMount{
		{
			Name:      binVolumeName,
			MountPath: binPath,
		},
		{
			Name:      outputsVolumeName,
			MountPath: outputsPath,
		},
	}
	inputsIndex := contract.InputsIndex{
		Files: map[string]contract.InputFile{},
	}
	for fileIndex, filePath := range slices.Sorted(maps.Keys(files)) {
		if !path.IsAbs(filePath) {
			return nil, nil, errdefs.Errorf(errdefs.ErrInvalid, "file %s: the path must be absolute", filePath)
		}
		content := files[filePath]
		inputFile := contract.InputFile{
			PreparedPath: fmt.Sprintf("files/%d", fileIndex),
		}
		// An empty file has one chunk, which is empty.
		chunkCount := max(1, (len(content)+maxSecretContentSize-1)/maxSecretContentSize)
		for chunkIndex := range chunkCount {
			chunkStart := chunkIndex * maxSecretContentSize
			chunkEnd := min(chunkStart+maxSecretContentSize, len(content))
			inputChunk := inputSecrets.addInput(fmt.Sprintf("file.%d.%d", fileIndex, chunkIndex), content[chunkStart:chunkEnd])
			inputFile.Chunks = append(inputFile.Chunks, inputChunk)
		}
		inputsIndex.Files[filePath] = inputFile
		installerMounts = append(installerMounts, corev1.VolumeMount{
			Name:      workVolumeName,
			MountPath: filePath,
			SubPath:   inputFile.PreparedPath,
		})
	}
	inputsIndexJSON, err := json.Marshal(inputsIndex)
	if err != nil {
		return nil, nil, err
	}
	// The index is written last, because it has the place of every file. gill reads
	// it in the first Secret, beside the key.
	firstSecret := inputSecrets.secrets[0]
	firstSecret.Data[contract.IndexEntry] = inputsIndexJSON

	// Volumes
	volumes := []corev1.Volume{
		{
			Name: workVolumeName,
			VolumeSource: corev1.VolumeSource{
				EmptyDir: &corev1.EmptyDirVolumeSource{Medium: corev1.StorageMediumMemory},
			},
		},
		{
			Name: binVolumeName,
			VolumeSource: corev1.VolumeSource{
				EmptyDir: &corev1.EmptyDirVolumeSource{Medium: corev1.StorageMediumMemory},
			},
		},
		{
			Name: outputsVolumeName,
			VolumeSource: corev1.VolumeSource{
				EmptyDir: &corev1.EmptyDirVolumeSource{},
			},
		},
	}
	prepareMounts := []corev1.VolumeMount{
		{
			Name:      workVolumeName,
			MountPath: workPath,
		},
		{
			Name:      binVolumeName,
			MountPath: binPath,
		},
	}
	for secretIndex, secret := range inputSecrets.secrets {
		secretVolumeName := fmt.Sprintf("in-%d", secretIndex)
		volumes = append(volumes, corev1.Volume{
			Name: secretVolumeName,
			VolumeSource: corev1.VolumeSource{
				Secret: &corev1.SecretVolumeSource{SecretName: secret.Name},
			},
		})
		prepareMounts = append(prepareMounts, corev1.VolumeMount{
			Name:      secretVolumeName,
			MountPath: path.Join(inputsPath, secret.Name),
			ReadOnly:  true,
		})
	}

	// Containers. The images that nemo built have gill. For any other image,
	// gill comes from its own image.
	gillImage := operation.Image
	if !isBuiltByNemo {
		gillImage = d.settings.GillImage
		if gillImage == "" {
			gillImage = DefaultGillImage + ":" + getNemoVersion()
		}
	}
	prepareContainer := corev1.Container{
		Name:  prepareContainerName,
		Image: gillImage,
		Command: []string{
			"/gill", "prepare",
			"--inputs", inputsPath,
			"--work", workPath,
			"--bin", binPath,
		},
		ImagePullPolicy: corev1.PullIfNotPresent,
		SecurityContext: newSecurityContext(),
		VolumeMounts:    prepareMounts,
	}
	installerContainer := corev1.Container{
		Name:            installerContainerName,
		Image:           operation.Image,
		Command:         []string{contract.GillPath, "entrypoint", "--", installerPath},
		ImagePullPolicy: corev1.PullIfNotPresent,
		Env:             installerVariables,
		VolumeMounts:    installerMounts,
	}
	// The installer of another tool may need more rights than gill, so it keeps the
	// defaults of the cluster.
	if isBuiltByNemo {
		installerContainer.SecurityContext = newSecurityContext()
	}

	// Job
	runLabels := labels.NewRunLabels(labels.RunDescription{
		Stack:         operation.Stack,
		Installation:  operation.Installation,
		RunID:         operation.RunID,
		Target:        operation.Target.String(),
		Action:        operation.Action,
		Modifies:      operation.Modifies,
		PreviousRunID: operation.PreviousRunID,
	})
	runLabels["app.kubernetes.io/managed-by"] = "nemo"
	for _, secret := range inputSecrets.secrets {
		secret.Namespace = d.settings.Namespace
		secret.Labels = runLabels
	}

	var deadlineSeconds *int64
	if operation.Deadline > 0 {
		deadlineSeconds = new(int64(operation.Deadline.Seconds()))
	}
	ttl := cmp.Or(time.Duration(d.settings.TTL), operation.Deadline, DefaultTTL)
	gracePeriod := time.Duration(d.settings.GracePeriod)

	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:      jobName,
			Namespace: d.settings.Namespace,
			Labels:    runLabels,
		},
		Spec: batchv1.JobSpec{
			BackoffLimit:            new(int32(0)),
			ActiveDeadlineSeconds:   deadlineSeconds,
			TTLSecondsAfterFinished: new(int32(ttl.Seconds())),
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: runLabels,
				},
				Spec: corev1.PodSpec{
					RestartPolicy:                 corev1.RestartPolicyNever,
					AutomountServiceAccountToken:  new(false),
					EnableServiceLinks:            new(false),
					TerminationGracePeriodSeconds: new(int64(gracePeriod.Seconds())),
					InitContainers:                []corev1.Container{prepareContainer},
					Containers:                    []corev1.Container{installerContainer},
					Volumes:                       volumes,
				},
			},
		},
	}
	return job, inputSecrets.secrets, nil
}

// findJob finds the Job of a run by its labels. If the cluster does not answer,
// it tries again.
func (d *Driver) findJob(ctx context.Context, kubernetesClient kubernetes.Interface, runReference driver.RunReference) (batchv1.Job, error) {
	var jobs *batchv1.JobList
	err := pollCluster(ctx, d.pollInterval, func() (bool, error) {
		listedJobs, err := kubernetesClient.BatchV1().Jobs(d.settings.Namespace).List(ctx, metav1.ListOptions{
			LabelSelector: strings.Join([]string{
				labels.RunStack + "=" + runReference.Stack,
				labels.RunTarget + "=" + labels.HashValue(runReference.Target.String()),
				labels.Installation + "=" + runReference.Installation,
				labels.Run + "=" + runReference.RunID,
			}, ","),
		})
		if err != nil {
			return false, err
		}
		jobs = listedJobs
		return true, nil
	})
	if err != nil {
		return batchv1.Job{}, err
	}
	if len(jobs.Items) == 0 {
		return batchv1.Job{}, errdefs.Errorf(errdefs.ErrNotFound, "no Job found for run %s of %s", runReference.RunID, runReference.Installation)
	}
	return jobs.Items[0], nil
}

// findEndCondition returns the condition that a cluster adds to a Job when it has
// ended, or nil. Its type is Complete if the installer succeeded, or Failed.
func findEndCondition(job batchv1.Job) *batchv1.JobCondition {
	for _, condition := range job.Status.Conditions {
		if condition.Type != batchv1.JobComplete && condition.Type != batchv1.JobFailed {
			continue
		}
		if condition.Status == corev1.ConditionTrue {
			return &condition
		}
	}
	return nil
}

// newSecurityContext returns the security context of a container that runs
// gill, which needs no rights.
func newSecurityContext() *corev1.SecurityContext {
	return &corev1.SecurityContext{
		RunAsUser:                new(int64(65532)),
		RunAsNonRoot:             new(true),
		AllowPrivilegeEscalation: new(false),
		ReadOnlyRootFilesystem:   new(true),
		Capabilities: &corev1.Capabilities{
			Drop: []corev1.Capability{"ALL"},
		},
		SeccompProfile: &corev1.SeccompProfile{
			Type: corev1.SeccompProfileTypeRuntimeDefault,
		},
	}
}

// getNemoVersion returns the version of nemo in this program.
func getNemoVersion() string {
	buildInfo, ok := debug.ReadBuildInfo()
	if !ok {
		return "latest"
	}
	return findNemoVersion(buildInfo)
}

// findNemoVersion returns the version of the nemo module, as the tag of the image of gill
// has it: without the v. The program may be nemo, or another one that uses nemo as a
// library, such as the Terraform provider.
func findNemoVersion(buildInfo *debug.BuildInfo) string {
	if buildInfo.Main.Path == "github.com/sntns/nemo" && buildInfo.Main.Version != "" && buildInfo.Main.Version != "(devel)" {
		return strings.TrimPrefix(buildInfo.Main.Version, "v")
	}
	for _, module := range buildInfo.Deps {
		if module.Path == "github.com/sntns/nemo" {
			return strings.TrimPrefix(module.Version, "v")
		}
	}
	return "latest"
}
