package kubernetes_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/sntns/nemo/next/internal/kubesim"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/driver/kubernetes"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/plugin"
	"github.com/sntns/nemo/next/pkg/target"
)

// nemoBundle is a bundle that nemo built.
const nemoBundle = `{"schemaVersion":"1.2.0","name":"api","version":"1.0.0","invocationImages":[{"imageType":"docker","image":"api:1"}],` +
	`"custom":{"io.nemo.contract":2,"io.nemo.compose":{"schemaVersion":"1.0.0","compose":[{"config":{"services":{"api":{"image":"api:1"}}}}]}}}`

// A later nemo finds the Job of a run by these names and labels, and the gill of
// its pod reads these Secrets. UPDATE_GOLDEN=1 writes the file again.
func TestJob(t *testing.T) {
	const goldenPath = "testdata/job.golden.json"
	client := fake.NewClientset()
	config := plugin.Config{
		Settings: plugin.Settings{
			Place: "installer.kubernetes",
			JSON:  []byte(`{"namespace":"nemo"}`),
		},
		Events: event.Discard,
	}
	kubernetesDriver, err := kubernetes.New(config, kubernetes.WithClient(client))
	if err != nil {
		t.Fatal(err)
	}
	operation := driver.Operation{
		RunReference: driver.RunReference{
			Stack:        "shop",
			Installation: "api",
			RunID:        "01B",
			Target:       target.Identity{Kind: "swarm", ID: "k2x9"},
		},
		Action:        "upgrade",
		Modifies:      true,
		PreviousRunID: "01A",
		Deadline:      5 * time.Minute,
		Image:         "registry.example.com/shop/api" + imageDigest,
		Bundle:        []byte(nemoBundle),
		Environment:   map[string]string{"REGION": "gra"},
		Files:         map[string][]byte{"/cnab/app/tfvars": []byte("a = 1")},
		Outputs:       map[string]string{"url": "/cnab/app/outputs/url"},
	}

	if err := kubernetesDriver.Start(t.Context(), operation); err != nil {
		t.Fatal(err)
	}

	jobs, err := client.BatchV1().Jobs(namespace).List(t.Context(), metav1.ListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	secrets, err := client.CoreV1().Secrets(namespace).List(t.Context(), metav1.ListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// The key of a run is random.
	if runKey := secrets.Items[0].Data["key"]; len(runKey) != 32 {
		t.Errorf("expected a key of 32 bytes, got %d", len(runKey))
	}
	secrets.Items[0].Data["key"] = nil
	// The fake cluster dates what was written.
	for jobIndex := range jobs.Items {
		jobs.Items[jobIndex].ManagedFields = nil
	}
	for secretIndex := range secrets.Items {
		secrets.Items[secretIndex].ManagedFields = nil
	}
	objects, err := json.MarshalIndent([]any{jobs.Items, secrets.Items}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	objects = append(objects, '\n')

	if os.Getenv("UPDATE_GOLDEN") != "" {
		if err := os.WriteFile(goldenPath, objects, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	expectedObjects, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(objects, expectedObjects) {
		t.Errorf("expected %s, got %s", expectedObjects, objects)
	}
}

func TestSettings(t *testing.T) {
	cluster := newCluster(t)
	settings := `{"namespace":"nemo","ttl":"2h","gracePeriod":"45s","gillImage":"registry.example.com/gill:1"}`
	operation := newSucceedOperation("01")

	if err := newDriverWithSettings(t, cluster, settings, event.Discard).Start(t.Context(), operation); err != nil {
		t.Fatal(err)
	}

	job, err := cluster.Client.BatchV1().Jobs("nemo").Get(t.Context(), kubernetes.JobName(operation), metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if *job.Spec.TTLSecondsAfterFinished != 7200 {
		t.Errorf("expected a TTL of 7200 seconds, got %d", *job.Spec.TTLSecondsAfterFinished)
	}
	podSpec := job.Spec.Template.Spec
	if *podSpec.TerminationGracePeriodSeconds != 45 {
		t.Errorf("expected a grace period of 45 seconds, got %d", *podSpec.TerminationGracePeriodSeconds)
	}
	if podSpec.InitContainers[0].Image != "registry.example.com/gill:1" {
		t.Errorf("expected the image of gill of the settings, got %s", podSpec.InitContainers[0].Image)
	}
}

func TestDefaults(t *testing.T) {
	if kubernetes.DefaultGillImage != "ghcr.io/sntns/gill" {
		t.Errorf("expected the image ghcr.io/sntns/gill, got %s", kubernetes.DefaultGillImage)
	}
	if kubernetes.DefaultTTL != time.Hour {
		t.Errorf("expected a TTL of one hour, got %s", kubernetes.DefaultTTL)
	}
	if kubernetes.DefaultGracePeriod != 30*time.Second {
		t.Errorf("expected a grace period of 30 seconds, got %s", kubernetes.DefaultGracePeriod)
	}
}

// Another version of nemo finds a Job by its name. The names api.v1 and api-v1
// are the same for Kubernetes: a hash tells them apart.
func TestJobName(t *testing.T) {
	testCases := []struct {
		name         string
		runReference driver.RunReference
		expectedName string
	}{
		{
			name: "a dot in the name",
			runReference: driver.RunReference{
				Stack:        "shop",
				Installation: "api.v1",
				Target:       target.Identity{Kind: "swarm", ID: "k2x9"},
			},
			expectedName: "nemo-run-shop-api-v1-c70dc4d2bf67-01a-f04a1d3b87",
		},
		{
			name: "a dash in the name",
			runReference: driver.RunReference{
				Stack:        "shop",
				Installation: "api-v1",
				Target:       target.Identity{Kind: "swarm", ID: "k2x9"},
			},
			expectedName: "nemo-run-shop-api-v1-c70dc4d2bf67-01a-ad22403d16",
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			jobName := kubernetes.JobName(driver.Operation{
				RunReference:  testCase.runReference,
				Modifies:      true,
				PreviousRunID: "01A",
			})
			if jobName != testCase.expectedName {
				t.Errorf("expected %s, got %s", testCase.expectedName, jobName)
			}
		})
	}
}

func TestJobNameOfLongNames(t *testing.T) {
	jobName := kubernetes.JobName(driver.Operation{
		RunReference: driver.RunReference{
			Stack:        strings.Repeat("s", 40),
			Installation: strings.Repeat("i", 40),
			RunID:        "01JG3ABCDEFGHJKMNPQRSTVWXY",
		},
	})
	if len(jobName) > 63 {
		t.Errorf("expected %s to have at most 63 characters, got %d", jobName, len(jobName))
	}
}

// The cluster stops an installer that nobody watches any more, and removes its
// Job. The pod has no right that it does not need.
func TestJobLimits(t *testing.T) {
	cluster := newCluster(t)
	operation := newSucceedOperation("01")
	operation.Deadline = 30 * time.Minute
	if err := newDriver(t, cluster).Start(t.Context(), operation); err != nil {
		t.Fatal(err)
	}

	job, err := cluster.Client.BatchV1().Jobs(namespace).Get(t.Context(), kubernetes.JobName(operation), metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if job.Spec.ActiveDeadlineSeconds == nil || *job.Spec.ActiveDeadlineSeconds != 1800 {
		t.Errorf("expected the deadline of the operation, got %v", job.Spec.ActiveDeadlineSeconds)
	}
	if job.Spec.TTLSecondsAfterFinished == nil || *job.Spec.TTLSecondsAfterFinished != 1800 {
		t.Errorf("expected the deadline as the TTL, got %v", job.Spec.TTLSecondsAfterFinished)
	}
	podSpec := job.Spec.Template.Spec
	if *job.Spec.BackoffLimit != 0 || podSpec.RestartPolicy != corev1.RestartPolicyNever {
		t.Errorf("expected a Job that runs the installer once, got %+v", job.Spec)
	}
	if *podSpec.AutomountServiceAccountToken || *podSpec.EnableServiceLinks {
		t.Errorf("expected a pod without access to the cluster, got %+v", podSpec)
	}
	prepareSecurityContext := podSpec.InitContainers[0].SecurityContext
	if prepareSecurityContext.RunAsUser == nil || *prepareSecurityContext.RunAsUser != 65532 {
		t.Errorf("expected gill prepare to run as the user 65532, got %+v", prepareSecurityContext)
	}

	secrets, err := cluster.Client.CoreV1().Secrets(namespace).List(t.Context(), metav1.ListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(secrets.Items) == 0 {
		t.Fatal("expected a Secret, got none")
	}
	for _, secret := range secrets.Items {
		if secret.Immutable == nil || !*secret.Immutable {
			t.Errorf("expected the Secret %s to be immutable", secret.Name)
		}
		if len(secret.OwnerReferences) != 1 || secret.OwnerReferences[0].UID != job.UID {
			t.Errorf("expected the Job to own the Secret %s, got %+v", secret.Name, secret.OwnerReferences)
		}
	}
}

// gill needs no right in its container. The installer of another tool may.
func TestInstallerSecurityContext(t *testing.T) {
	testCases := []struct {
		name             string
		bundle           string
		expectedHardened bool
	}{
		{
			name:             "bundle built by nemo",
			bundle:           nemoBundle,
			expectedHardened: true,
		},
		{
			name:             "bundle of another tool",
			bundle:           opaqueBundle,
			expectedHardened: false,
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			cluster := newCluster(t)
			operation := newSucceedOperation("01")
			operation.Bundle = []byte(testCase.bundle)
			if err := newDriver(t, cluster).Start(t.Context(), operation); err != nil {
				t.Fatal(err)
			}

			job, err := cluster.Client.BatchV1().Jobs(namespace).Get(t.Context(), kubernetes.JobName(operation), metav1.GetOptions{})
			if err != nil {
				t.Fatal(err)
			}
			securityContext := job.Spec.Template.Spec.Containers[0].SecurityContext
			isHardened := securityContext != nil &&
				*securityContext.RunAsNonRoot &&
				*securityContext.ReadOnlyRootFilesystem &&
				!*securityContext.AllowPrivilegeEscalation
			if isHardened != testCase.expectedHardened {
				t.Errorf("expected hardened %t, got %+v", testCase.expectedHardened, securityContext)
			}
		})
	}
}

// Linux refuses a larger value of the environment.
func TestStartWithLargeEnvironmentValue(t *testing.T) {
	kubernetesDriver := newDriver(t, newCluster(t))
	operation := newSucceedOperation("01")
	operation.Environment = map[string]string{"LARGE": strings.Repeat("x", 120<<10+1)}

	err := kubernetesDriver.Start(t.Context(), operation)

	if !errors.Is(err, errdefs.ErrUnsupported) {
		t.Fatalf("expected unsupported, got %v", err)
	}
	if !strings.Contains(err.Error(), "environment variable LARGE has more than 122880 bytes") {
		t.Errorf("expected an error with the name of the large value, got %v", err)
	}
}

// Kubernetes refuses a larger Secret: a large file is in several.
func TestStartWithLargeFile(t *testing.T) {
	const maxSecretSize = 768 << 10
	cluster := newCluster(t)
	operation := newSucceedOperation("01")
	operation.Files = map[string][]byte{"/cnab/app/large": make([]byte, maxSecretSize+1)}
	if err := newDriver(t, cluster).Start(t.Context(), operation); err != nil {
		t.Fatal(err)
	}

	secrets, err := cluster.Client.CoreV1().Secrets(namespace).List(t.Context(), metav1.ListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	chunkSizes := map[string]int{}
	for _, secret := range secrets.Items {
		for key, value := range secret.Data {
			if strings.HasPrefix(key, "file.0.") {
				chunkSizes[key] = len(value)
			}
		}
	}
	if len(chunkSizes) != 2 || chunkSizes["file.0.0"] != maxSecretSize || chunkSizes["file.0.1"] != 1 {
		t.Errorf("expected a chunk of %d bytes and one of 1, got %v", maxSecretSize, chunkSizes)
	}
}

func TestStartWithUnpinnedImage(t *testing.T) {
	operation := newSucceedOperation("01")
	operation.Image = "legacy-installer"

	err := newDriver(t, newCluster(t)).Start(t.Context(), operation)

	if !errors.Is(err, errdefs.ErrInvalid) {
		t.Errorf("expected invalid, got %v", err)
	}
}

// The installer runs in the cluster. It is given the address of the target when
// it has one that the cluster can reach. Another target is refused, with what to
// do.
func TestStartWithAccess(t *testing.T) {
	testCases := []struct {
		name                string
		endpoint            *target.Endpoint
		expectedEnvironment map[string]string
		expectedKey         string
		expectedError       error
	}{
		{
			name: "no access",
			expectedEnvironment: map[string]string{
				"DOCKER_HOST":       "",
				"DOCKER_TLS_VERIFY": "",
			},
		},
		{
			name: "tcp with TLS",
			endpoint: &target.Endpoint{
				Host: "tcp://vm1:2376",
				CA:   []byte("ca"),
				Cert: []byte("cert"),
				Key:  []byte("key"),
			},
			expectedEnvironment: map[string]string{
				"DOCKER_HOST":       "tcp://vm1:2376",
				"DOCKER_TLS_VERIFY": "1",
			},
			expectedKey: "key",
		},
		{
			name:          "local socket",
			endpoint:      &target.Endpoint{Host: "unix:///var/run/docker.sock"},
			expectedError: errdefs.ErrUnsupported,
		},
		{
			name:          "ssh",
			endpoint:      &target.Endpoint{Host: "ssh://core@vm1"},
			expectedError: errdefs.ErrUnsupported,
		},
		{
			name:          "no address",
			endpoint:      &target.Endpoint{},
			expectedError: errdefs.ErrUnsupported,
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			cluster := kubesim.New(t)
			processes := make(chan *kubesim.Process, 1)
			cluster.RegisterProgram("legacy-installer", func(_ context.Context, process *kubesim.Process) int {
				processes <- process
				return 0
			})
			kubernetesDriver := newDriver(t, cluster)
			operation := newLegacyOperation("01")
			if testCase.endpoint != nil {
				operation.Access = new(target.NewDockerAccess(*testCase.endpoint))
			}

			err := kubernetesDriver.Start(t.Context(), operation)

			if !errors.Is(err, testCase.expectedError) {
				t.Fatalf("expected %v, got %v", testCase.expectedError, err)
			}
			if err != nil {
				if !strings.Contains(err.Error(), "tcp://") {
					t.Errorf("expected an error with the addresses that work, got %v", err)
				}
				return
			}
			if _, err := kubernetesDriver.Wait(t.Context(), operation.RunReference, operation.Outputs); err != nil {
				t.Fatal(err)
			}
			process := <-processes
			for name, expectedValue := range testCase.expectedEnvironment {
				value, ok := process.Env[name]
				if value != expectedValue || ok != (expectedValue != "") {
					t.Errorf("expected %s=%q, got %q", name, expectedValue, value)
				}
			}
			if key := string(process.Files[target.CertificatesPath+"/key.pem"]); key != testCase.expectedKey {
				t.Errorf("expected the key %q, got %q", testCase.expectedKey, key)
			}
		})
	}
}
