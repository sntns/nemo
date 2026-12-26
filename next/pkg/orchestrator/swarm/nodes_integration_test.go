//go:build integration

package swarm_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	api "github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/internal/dockerhost"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/orchestrator/swarm"
	"github.com/sntns/nemo/next/pkg/plugin"
	"github.com/sntns/nemo/next/pkg/target"
)

// newGlobalSpecWithVolume describes a service that mounts a volume on every node. Swarm
// makes the volume there with the labels of the service, as gill asks it to.
func newGlobalSpecWithVolume(service target.Attachment, volumeName string) api.ServiceSpec {
	serviceSpec := newServiceSpec("", service)
	serviceSpec.Mode = api.ServiceMode{Global: &api.GlobalService{}}
	serviceSpec.TaskTemplate.ContainerSpec.Mounts = []mount.Mount{
		{
			Type:   mount.TypeVolume,
			Source: volumeName,
			Target: "/data",
			VolumeOptions: &mount.VolumeOptions{
				Labels: newServiceLabels(service),
			},
		},
	}
	return serviceSpec
}

// getNodeInfo returns the ID that a node has in its Swarm, and its hostname.
func (env *swarmEnv) getNodeInfo(nodeClient client.APIClient) (nodeID, hostname string) {
	env.t.Helper()
	result, err := nodeClient.Info(context.Background(), client.InfoOptions{})
	if err != nil {
		env.t.Fatal(err)
	}
	return result.Info.Swarm.NodeID, result.Info.Name
}

func (env *swarmEnv) setNodeAvailability(nodeClient client.APIClient, availability api.NodeAvailability) {
	env.t.Helper()
	nodeID, _ := env.getNodeInfo(nodeClient)
	result, err := env.managerClient.NodeInspect(context.Background(), nodeID, client.NodeInspectOptions{})
	if err != nil {
		env.t.Fatal(err)
	}
	nodeSpec := result.Node.Spec
	nodeSpec.Availability = availability
	_, err = env.managerClient.NodeUpdate(context.Background(), nodeID, client.NodeUpdateOptions{
		Version: result.Node.Version,
		Spec:    nodeSpec,
	})
	if err != nil {
		env.t.Fatal(err)
	}
}

// The Docker of a manager sees its own volumes alone.
func TestListAndRemoveVolumesOfEveryNode(t *testing.T) {
	env := newMultiNodeEnv(t)
	shop := env.openStack("shop")
	if err := shop.CreateVolume(t.Context(), target.Volume{Name: "shop_shared", Hash: "sha256:1"}); err != nil {
		t.Fatal(err)
	}
	apiID := env.createService(newGlobalSpecWithVolume(newAttachment("api"), "shop_shared"))
	databaseID := env.createService(newGlobalSpecWithVolume(newAttachment("db"), "shop_db"))
	env.createVolume(env.workerClients[0], "shop_left", map[string]string{
		labels.Stack:        "shop",
		labels.Installation: "old",
	})
	env.waitForTasks(apiID)
	env.waitForTasks(databaseID)

	volumes, err := shop.ListVolumes(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	expectedVolumes := []target.VolumeSummary{
		{Name: "shop_db", Installation: "api"},
		{Name: "shop_left", Installation: "old"},
		{Name: "shop_shared"},
	}
	if !slices.Equal(volumes, expectedVolumes) {
		t.Fatalf("expected the volumes %+v, got %+v", expectedVolumes, volumes)
	}
	err = shop.RemoveVolume(t.Context(), "shop_db")
	if !errors.Is(err, errdefs.ErrConflict) {
		t.Errorf("expected a conflict while a service has the volume, got %v", err)
	}

	// The containers go a moment after their service, on each node.
	env.removeService(apiID)
	env.removeService(databaseID)
	for _, volume := range volumes {
		if err := shop.RemoveVolume(t.Context(), volume.Name); err != nil {
			t.Errorf("expected %s to be removed, got %v", volume.Name, err)
		}
		for i, nodeClient := range env.listNodeClients() {
			if env.hasVolume(nodeClient, volume.Name) {
				t.Errorf("expected node %d not to have %s any more", i, volume.Name)
			}
		}
	}
	env.checkNoServiceLeft()
}

func TestRemoveVolumeInUseOnWorker(t *testing.T) {
	env := newMultiNodeEnv(t)
	shop := env.openStack("shop")
	for _, nodeClient := range env.listNodeClients() {
		env.createVolume(nodeClient, "shop_data", map[string]string{labels.Stack: "shop"})
	}
	// A container that a person runs: Swarm has no task there.
	workerClient := env.workerClients[0]
	createdContainer, err := workerClient.ContainerCreate(t.Context(), client.ContainerCreateOptions{
		Config: &container.Config{Image: busyboxImage},
		HostConfig: &container.HostConfig{
			Mounts: []mount.Mount{
				{
					Type:   mount.TypeVolume,
					Source: "shop_data",
					Target: "/data",
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, err := workerClient.ContainerRemove(context.Background(), createdContainer.ID, client.ContainerRemoveOptions{})
		if err != nil {
			t.Error(err)
		}
	})

	err = shop.RemoveVolume(t.Context(), "shop_data")
	if !errors.Is(err, errdefs.ErrConflict) {
		t.Fatalf("expected a conflict, got %v", err)
	}
	_, workerHostname := env.getNodeInfo(workerClient)
	if !strings.Contains(err.Error(), "node "+workerHostname+": ") {
		t.Errorf("expected the error to name the node %s, got %v", workerHostname, err)
	}
}

func TestRemoveForeignVolumeOfWorker(t *testing.T) {
	env := newMultiNodeEnv(t)
	shop := env.openStack("shop")
	env.createVolume(env.managerClient, "shop_data", map[string]string{labels.Stack: "shop"})
	workerClient := env.workerClients[0]
	env.createVolume(workerClient, "shop_data", nil)

	err := shop.RemoveVolume(t.Context(), "shop_data")
	if !errors.Is(err, errdefs.ErrPrecondition) {
		t.Errorf("expected a volume that is not the stack's to be refused, got %v", err)
	}
	if !env.hasVolume(workerClient, "shop_data") {
		t.Error("expected the volume of the worker to stay")
	}
}

func TestRemoveImageFromEveryNode(t *testing.T) {
	env := newMultiNodeEnv(t)
	shop := env.openStack("shop")
	for _, nodeClient := range env.listNodeClients() {
		baseContainer, err := nodeClient.ContainerCreate(t.Context(), client.ContainerCreateOptions{
			Config: &container.Config{Image: busyboxImage},
		})
		if err != nil {
			t.Fatal(err)
		}
		_, err = nodeClient.ContainerCommit(t.Context(), baseContainer.ID, client.ContainerCommitOptions{
			Reference: "shop/api:1",
			Changes:   []string{"LABEL of=shop"},
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := nodeClient.ContainerRemove(t.Context(), baseContainer.ID, client.ContainerRemoveOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	apiSpec := newServiceSpec("", newAttachment("api"))
	apiSpec.Mode = api.ServiceMode{Global: &api.GlobalService{}}
	apiSpec.TaskTemplate.ContainerSpec.Image = "shop/api:1"
	apiID := env.createService(apiSpec)
	env.waitForTasks(apiID)

	err := shop.RemoveImage(t.Context(), "shop/api:1")
	if !errors.Is(err, errdefs.ErrConflict) {
		t.Errorf("expected a conflict while a service has the image, got %v", err)
	}

	env.removeService(apiID)
	if err := shop.RemoveImage(t.Context(), "shop/api:1"); err != nil {
		t.Errorf("expected the image to be removed, got %v", err)
	}
	if err := shop.RemoveImage(t.Context(), "shop/api:1"); err != nil {
		t.Errorf("expected no error for an image that is gone, got %v", err)
	}
	for i, nodeClient := range env.listNodeClients() {
		_, err := nodeClient.ImageInspect(t.Context(), "shop/api:1")
		if !errdefs.IsNotFound(err) {
			t.Errorf("expected node %d not to have the image any more, got %v", i, err)
		}
	}
}

// createVolumeOnEachNode creates shop_0 on the manager, shop_1 on the first worker and so
// on, and returns their names.
func (env *swarmEnv) createVolumeOnEachNode() []string {
	env.t.Helper()
	var volumeNames []string
	for i, nodeClient := range env.listNodeClients() {
		volumeName := fmt.Sprintf("shop_%d", i)
		env.createVolume(nodeClient, volumeName, map[string]string{labels.Stack: "shop"})
		volumeNames = append(volumeNames, volumeName)
	}
	return volumeNames
}

// checkListedVolumes checks the names of the volumes of the stack.
func checkListedVolumes(t *testing.T, opened *swarm.Orchestrator, expectedNames []string) {
	t.Helper()
	volumes, err := opened.ListVolumes(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var volumeNames []string
	for _, volume := range volumes {
		volumeNames = append(volumeNames, volume.Name)
	}
	if !slices.Equal(volumeNames, expectedNames) {
		t.Errorf("expected the volumes %q, got %q", expectedNames, volumeNames)
	}
}

// listWarnings returns the warnings that nemo gave.
func (env *swarmEnv) listWarnings() []string {
	var warnings []string
	for _, recordedEvent := range env.events.Events() {
		if recordedEvent.Kind == event.Warning {
			warnings = append(warnings, recordedEvent.Text)
		}
	}
	return warnings
}

// A drained manager still answers for its own volumes: nothing is missing.
func TestListVolumesWithDrainedManager(t *testing.T) {
	env := newMultiNodeEnv(t)
	volumeNames := env.createVolumeOnEachNode()
	t.Cleanup(func() { env.setNodeAvailability(env.managerClient, api.NodeAvailabilityActive) })
	env.setNodeAvailability(env.managerClient, api.NodeAvailabilityDrain)

	checkListedVolumes(t, env.openStack("shop"), volumeNames)

	warnings := env.listWarnings()
	for _, workerClient := range env.workerClients {
		_, workerHostname := env.getNodeInfo(workerClient)
		for _, warning := range warnings {
			if strings.Contains(warning, workerHostname) {
				t.Errorf("expected no warning about %s, got %q", workerHostname, warning)
			}
		}
	}
}

// A drained worker takes no task: nemo says that it could not ask it, and asks the
// others.
func TestListVolumesWithDrainedWorkers(t *testing.T) {
	env := newMultiNodeEnv(t)
	env.createVolumeOnEachNode()
	for _, workerClient := range env.workerClients {
		t.Cleanup(func() { env.setNodeAvailability(workerClient, api.NodeAvailabilityActive) })
		env.setNodeAvailability(workerClient, api.NodeAvailabilityDrain)
	}

	checkListedVolumes(t, env.openStack("shop"), []string{"shop_0"})

	warnings := env.listWarnings()
	for _, workerClient := range env.workerClients {
		_, workerHostname := env.getNodeInfo(workerClient)
		isWarned := slices.ContainsFunc(warnings, func(warning string) bool {
			return strings.Contains(warning, workerHostname)
		})
		if !isWarned {
			t.Errorf("expected a warning about %s, got %q", workerHostname, warnings)
		}
	}
}

func TestListVolumesWithoutGill(t *testing.T) {
	testCases := []struct {
		name          string
		gillImage     string
		expectedError string
	}{
		{
			name:          "no bundle has it",
			gillImage:     "",
			expectedError: "the records of stack shop have no bundle built by nemo",
		},
		{
			name:          "its image is not found",
			gillImage:     "localhost:5071/none:1",
			expectedError: "the program that nemo runs on node ",
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			env := newMultiNodeEnv(t)
			openedOrchestrator, err := swarm.Open(plugin.Config{
				Stack:        "shop",
				Keychain:     dockerhost.NewKeychain(),
				GetGillImage: func() string { return testCase.gillImage },
			})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = openedOrchestrator.Close() }()

			_, err = openedOrchestrator.(*swarm.Orchestrator).ListVolumes(t.Context())
			if err == nil || !strings.Contains(err.Error(), testCase.expectedError) {
				t.Errorf("expected an error with %q, got %v", testCase.expectedError, err)
			}
			env.checkNoServiceLeft()
		})
	}
}
