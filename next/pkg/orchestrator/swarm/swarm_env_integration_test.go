//go:build integration

package swarm_test

import (
	"archive/tar"
	"bytes"
	"cmp"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	api "github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/client"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/sntns/nemo/next/internal/dockerhost"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/orchestrator/swarm"
	"github.com/sntns/nemo/next/pkg/plugin"
	"github.com/sntns/nemo/next/pkg/target"
)

const (
	busyboxImage = "busybox:1.37"
	gillImage    = "gill:test"

	// workersVariable names the Dockers of the workers, as many as there are:
	// "tcp://127.0.0.1:2381 tcp://127.0.0.1:2382". DOCKER_HOST is that of a manager.
	workersVariable = "NEMO_TEST_WORKERS"

	// waitCommand ends as soon as it is asked to.
	waitCommand = "trap 'exit 0' TERM; while :; do sleep 0.1; done"
)

// swarmEnv is a Swarm where the stacks shop and blog are the test's.
type swarmEnv struct {
	t             *testing.T
	managerClient client.APIClient
	workerClients []client.APIClient
	events        *event.Recorder
}

func newSwarmEnv(t *testing.T) *swarmEnv {
	t.Helper()
	managerClient, err := client.New(client.FromEnv)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = managerClient.Close() })
	env := &swarmEnv{
		t:             t,
		managerClient: managerClient,
		events:        &event.Recorder{},
	}
	for _, workerHost := range strings.Fields(os.Getenv(workersVariable)) {
		workerClient, err := client.New(client.WithHost(workerHost))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = workerClient.Close() })
		env.workerClients = append(env.workerClients, workerClient)
	}
	env.removeAll()
	t.Cleanup(env.removeAll)
	return env
}

// newMultiNodeEnv skips a test that a Swarm of one node cannot run.
func newMultiNodeEnv(t *testing.T) *swarmEnv {
	t.Helper()
	env := newSwarmEnv(t)
	if len(env.workerClients) == 0 {
		t.Skip("it takes a second node: " + workersVariable)
	}
	env.importGillImage()
	return env
}

// listNodeClients returns the Docker of each node: the manager's is the first.
func (env *swarmEnv) listNodeClients() []client.APIClient {
	return append([]client.APIClient{env.managerClient}, env.workerClients...)
}

// isTestName says that a test made what has this name.
func isTestName(name string) bool {
	return strings.HasPrefix(name, "shop") || strings.HasPrefix(name, "blog") || strings.HasPrefix(name, "nemo-node-")
}

// removeAll removes what the tests make.
func (env *swarmEnv) removeAll() {
	env.t.Helper()
	ctx := context.Background()
	services, err := env.managerClient.ServiceList(ctx, client.ServiceListOptions{})
	if err != nil {
		env.t.Fatal(err)
	}
	for _, service := range services.Items {
		if !isTestName(service.Spec.Name) {
			continue
		}
		if _, err := env.managerClient.ServiceRemove(ctx, service.ID, client.ServiceRemoveOptions{}); err != nil {
			env.t.Fatal(err)
		}
	}
	env.waitFor("the tasks to go", func() bool {
		return env.countTasks() == 0
	})

	// A network and a volume are free a moment after the last task that used them.
	networks, err := env.managerClient.NetworkList(ctx, client.NetworkListOptions{})
	if err != nil {
		env.t.Fatal(err)
	}
	for _, networkSummary := range networks.Items {
		if !isTestName(networkSummary.Name) {
			continue
		}
		env.waitFor("the network "+networkSummary.Name+" to go", func() bool {
			_, err := env.managerClient.NetworkRemove(ctx, networkSummary.ID, client.NetworkRemoveOptions{})
			return errdefs.IsNotFound(err)
		})
	}
	for _, nodeClient := range env.listNodeClients() {
		volumes, err := nodeClient.VolumeList(ctx, client.VolumeListOptions{})
		if err != nil {
			env.t.Fatal(err)
		}
		for _, foundVolume := range volumes.Items {
			if !isTestName(foundVolume.Name) {
				continue
			}
			env.waitFor("the volume "+foundVolume.Name+" to go", func() bool {
				_, err := nodeClient.VolumeRemove(ctx, foundVolume.Name, client.VolumeRemoveOptions{})
				return err == nil
			})
		}
	}
}

// waitFor waits for a condition to hold, for a minute.
func (env *swarmEnv) waitFor(description string, isMet func() bool) {
	env.t.Helper()
	deadline := time.Now().Add(time.Minute)
	for time.Now().Before(deadline) {
		if isMet() {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	env.t.Fatalf("expected %s within one minute", description)
}

func (env *swarmEnv) openStack(stackName string) *swarm.Orchestrator {
	env.t.Helper()
	openedOrchestrator, err := swarm.Open(plugin.Config{
		Stack:        stackName,
		Keychain:     dockerhost.NewKeychain(),
		GetGillImage: func() string { return gillImage },
		Events:       env.events,
	})
	if err != nil {
		env.t.Fatal(err)
	}
	env.t.Cleanup(func() { _ = openedOrchestrator.Close() })
	return openedOrchestrator.(*swarm.Orchestrator)
}

// gillImport is done once for all the tests: the image is of the code as it is.
var gillImport sync.Once

// importGillImage puts an image that has gill node alone on every node.
func (env *swarmEnv) importGillImage() {
	env.t.Helper()
	gillImport.Do(func() {
		programFile := filepath.Join(env.t.TempDir(), "gill")
		buildCommand := exec.Command("go", "build", "-ldflags=-s -w", "-o", programFile, "./testdata/gill")
		buildCommand.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux")
		buildOutput, err := buildCommand.CombinedOutput()
		if err != nil {
			env.t.Fatalf("building gill: %v: %s", err, buildOutput)
		}
		program, err := os.ReadFile(programFile)
		if err != nil {
			env.t.Fatal(err)
		}

		var archiveContent bytes.Buffer
		archive := tar.NewWriter(&archiveContent)
		header := &tar.Header{
			Name: "gill",
			Mode: 0o755,
			Size: int64(len(program)),
		}
		if err := archive.WriteHeader(header); err != nil {
			env.t.Fatal(err)
		}
		if _, err := archive.Write(program); err != nil {
			env.t.Fatal(err)
		}
		if err := archive.Close(); err != nil {
			env.t.Fatal(err)
		}

		for _, nodeClient := range env.listNodeClients() {
			importSource := client.ImageImportSource{
				Source:     bytes.NewReader(archiveContent.Bytes()),
				SourceName: "-",
			}
			importProgress, err := nodeClient.ImageImport(env.t.Context(), importSource, gillImage, client.ImageImportOptions{
				Platform: ocispec.Platform{OS: "linux", Architecture: runtime.GOARCH},
			})
			if err != nil {
				env.t.Fatal(err)
			}
			if _, err := io.Copy(io.Discard, importProgress); err != nil {
				env.t.Fatal(err)
			}
			if err := importProgress.Close(); err != nil {
				env.t.Fatal(err)
			}
		}
	})
}

// newAttachment describes a service of the installation api of the shop.
func newAttachment(serviceName string) target.Attachment {
	return target.Attachment{
		Stack:        "shop",
		Installation: "api",
		Service:      serviceName,
	}
}

// newServiceLabels returns the labels that gill puts on a service. What a person runs by
// hand has no stack, and no label.
func newServiceLabels(service target.Attachment) map[string]string {
	if service.Stack == "" {
		return nil
	}
	return map[string]string{
		labels.Stack:        service.Stack,
		labels.Installation: service.Installation,
		labels.Bundle:       service.Installation,
		labels.Service:      service.Service,
		labels.Orchestrator: swarm.Name,
	}
}

// newServiceSpec describes a service of one replica as gill does, on a network if one is
// given.
func newServiceSpec(networkName string, service target.Attachment) api.ServiceSpec {
	serviceSpec := api.ServiceSpec{
		Annotations: api.Annotations{
			Name:   cmp.Or(service.Stack, "shop_by-hand") + "_" + service.Service,
			Labels: newServiceLabels(service),
		},
		Mode: api.ServiceMode{
			Replicated: &api.ReplicatedService{Replicas: new(uint64(1))},
		},
		TaskTemplate: api.TaskSpec{
			ContainerSpec: &api.ContainerSpec{
				Image:   busyboxImage,
				Command: []string{"sh", "-c", waitCommand},
				Labels:  newServiceLabels(service),
			},
		},
	}
	if service.Stack != "" {
		serviceSpec.Labels[labels.Hash] = "of-" + service.Service
	}
	if networkName != "" {
		serviceSpec.TaskTemplate.Networks = []api.NetworkAttachmentConfig{
			{
				Target:  networkName,
				Aliases: []string{service.Service},
			},
		}
	}
	return serviceSpec
}

func (env *swarmEnv) createService(serviceSpec api.ServiceSpec) string {
	env.t.Helper()
	createdService, err := env.managerClient.ServiceCreate(env.t.Context(), client.ServiceCreateOptions{Spec: serviceSpec})
	if err != nil {
		env.t.Fatal(err)
	}
	return createdService.ID
}

// inspectService returns a service with its status, which only a list has.
func (env *swarmEnv) inspectService(serviceID string) api.Service {
	env.t.Helper()
	services, err := env.managerClient.ServiceList(env.t.Context(), client.ServiceListOptions{
		Filters: client.Filters{}.Add("id", serviceID),
		Status:  true,
	})
	if err != nil {
		env.t.Fatal(err)
	}
	if len(services.Items) != 1 {
		env.t.Fatalf("expected one service %s, got %d", serviceID, len(services.Items))
	}
	return services.Items[0]
}

func (env *swarmEnv) removeService(serviceID string) {
	env.t.Helper()
	if _, err := env.managerClient.ServiceRemove(env.t.Context(), serviceID, client.ServiceRemoveOptions{}); err != nil {
		env.t.Fatal(err)
	}
}

// waitForTasks waits until every task of a service runs or, if it is a job, ended well.
func (env *swarmEnv) waitForTasks(serviceID string) {
	env.t.Helper()
	env.waitFor("the tasks of "+env.inspectService(serviceID).Spec.Name, func() bool {
		serviceStatus := env.inspectService(serviceID).ServiceStatus
		allRun := serviceStatus.DesiredTasks > 0 && serviceStatus.RunningTasks == serviceStatus.DesiredTasks
		allCompleted := serviceStatus.CompletedTasks > 0 && serviceStatus.RunningTasks == 0
		return allRun || allCompleted
	})
}

// countTasks counts the tasks that Swarm knows, whatever their state.
func (env *swarmEnv) countTasks() int {
	env.t.Helper()
	tasks, err := env.managerClient.TaskList(context.Background(), client.TaskListOptions{})
	if err != nil {
		env.t.Fatal(err)
	}
	return len(tasks.Items)
}

// checkNoServiceLeft fails if there is a service: what nemo runs on the nodes is one.
func (env *swarmEnv) checkNoServiceLeft() {
	env.t.Helper()
	services, err := env.managerClient.ServiceList(env.t.Context(), client.ServiceListOptions{})
	if err != nil {
		env.t.Fatal(err)
	}
	for _, service := range services.Items {
		env.t.Errorf("expected no service left, got %s", service.Spec.Name)
	}
}

func (env *swarmEnv) createVolume(nodeClient client.APIClient, volumeName string, volumeLabels map[string]string) {
	env.t.Helper()
	_, err := nodeClient.VolumeCreate(env.t.Context(), client.VolumeCreateOptions{
		Name:   volumeName,
		Labels: volumeLabels,
	})
	if err != nil {
		env.t.Fatal(err)
	}
}

func (env *swarmEnv) hasVolume(nodeClient client.APIClient, volumeName string) bool {
	env.t.Helper()
	_, err := nodeClient.VolumeInspect(env.t.Context(), volumeName, client.VolumeInspectOptions{})
	if err != nil && !errdefs.IsNotFound(err) {
		env.t.Fatal(err)
	}
	return err == nil
}

func (env *swarmEnv) inspectNetwork(opened *swarm.Orchestrator, declaredNetwork target.Network) target.NetworkInspection {
	env.t.Helper()
	inspections, err := opened.InspectNetworks(env.t.Context(), []target.Network{declaredNetwork})
	if err != nil {
		env.t.Fatal(err)
	}
	return inspections[0]
}
