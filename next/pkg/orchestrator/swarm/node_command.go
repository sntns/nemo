package swarm

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/internal/dockerhost"
	"github.com/sntns/nemo/next/pkg/contract"
	"github.com/sntns/nemo/next/pkg/docker"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/installer/node"
	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/target"
)

// unavailableNode is a node of the Swarm that accepts no task, so that nemo cannot
// run gill on it.
type unavailableNode struct {
	hostname string
	isDown   bool
}

// nodeResponse is the response of gill on a node of the Swarm. gill only knows the
// ID of its node.
type nodeResponse struct {
	contract.NodeResponse
	hostname string
}

// runNodeCommand runs gill node with these arguments on each node of the Swarm, and
// returns their responses. It also returns the nodes that accept no task, where gill
// did not run: the manager is never one of them, because nemo reaches its Docker.
// This Docker only has the volumes and the images of the manager, so a job of Swarm
// runs gill on the other nodes.
//
// planNodeID is the node of the plan that the command is for. It is empty when the
// command is for no node of the plan.
func (cluster *Orchestrator) runNodeCommand(ctx context.Context, planNodeID string, arguments []string) ([]nodeResponse, []unavailableNode, error) {
	dockerClient, err := cluster.connect()
	if err != nil {
		return nil, nil, err
	}
	info, err := dockerClient.Info(ctx)
	if err != nil {
		return nil, nil, err
	}
	swarmNodes, err := cluster.listSwarmNodes(ctx)
	if err != nil {
		return nil, nil, err
	}

	managerSwarmNodeID := info.Swarm.NodeID
	isManagerAvailable := false
	otherHostnames := map[string]string{} // by the ID of the node in the Swarm
	var unavailableNodes []unavailableNode
	for swarmNodeID, swarmNode := range swarmNodes {
		hostname := swarmNode.Description.Hostname
		isDown := swarmNode.Status.State == swarm.NodeStateDown
		isAvailable := !isDown && swarmNode.Spec.Availability == swarm.NodeAvailabilityActive
		switch {
		case swarmNodeID == managerSwarmNodeID:
			isManagerAvailable = isAvailable
		case isAvailable:
			otherHostnames[swarmNodeID] = hostname
		default:
			unavailableNodes = append(unavailableNodes, unavailableNode{hostname: hostname, isDown: isDown})
		}
	}
	slices.SortFunc(unavailableNodes, func(a, b unavailableNode) int { return cmp.Compare(a.hostname, b.hostname) })

	// Only the manager can answer: no job is needed.
	if len(otherHostnames) == 0 {
		managerResponse := nodeResponse{
			NodeResponse: node.AnswerNodeCommand(ctx, dockerClient, arguments),
			hostname:     info.Name,
		}
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		return []nodeResponse{managerResponse}, unavailableNodes, nil
	}

	// The manager accepts no task: it answers directly, and the job runs on the
	// other nodes.
	if !isManagerAvailable {
		managerResponse := nodeResponse{
			NodeResponse: node.AnswerNodeCommand(ctx, dockerClient, arguments),
			hostname:     info.Name,
		}
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		jobResponses, err := cluster.runNodeJob(ctx, planNodeID, otherHostnames, arguments)
		if err != nil {
			return nil, nil, err
		}
		return append([]nodeResponse{managerResponse}, jobResponses...), unavailableNodes, nil
	}

	// The job runs on the manager too, in place of a direct call. The address of the
	// target may be that of a load balancer in front of the managers: this call could
	// then reach another manager than the one that gave managerSwarmNodeID.
	hostnames := maps.Clone(otherHostnames)
	hostnames[managerSwarmNodeID] = swarmNodes[managerSwarmNodeID].Description.Hostname
	jobResponses, err := cluster.runNodeJob(ctx, planNodeID, hostnames, arguments)
	if err != nil {
		return nil, nil, err
	}
	return jobResponses, unavailableNodes, nil
}

// runNodeJob runs gill node once on each of these nodes, with a global job of Swarm,
// and reads the responses in the logs of the job. hostnames has the hostname of each
// node, by the ID of the node in the Swarm.
func (cluster *Orchestrator) runNodeJob(ctx context.Context, planNodeID string, hostnames map[string]string, arguments []string) (responses []nodeResponse, runError error) {
	dockerClient, err := cluster.connect()
	if err != nil {
		return nil, err
	}
	hostnameList := strings.Join(slices.Sorted(maps.Values(hostnames)), ", ")
	gillImage := ""
	if cluster.getGillImage != nil {
		gillImage = cluster.getGillImage()
	}
	if gillImage == "" {
		return nil, errdefs.Errorf(errdefs.ErrPrecondition, "cannot reach the volumes and the images of nodes %s: nemo has to run an installer image there, but the records of stack %s have no bundle built by nemo", hostnameList, cluster.stackName)
	}
	registryLogin, err := dockerhost.EncodeRegistryLogin(cluster.keychain, gillImage)
	if err != nil {
		return nil, err
	}

	// The same command has the same name, so that the next nemo finds the job that a
	// killed nemo left.
	jobName := "nemo-node-" + labels.HashValue(strings.Join(arguments, "\x00"))[:12]
	if err := cluster.removeNodeJob(ctx, jobName); err != nil {
		return nil, err
	}

	endStep := event.StartStep(cluster.events, event.Event{
		NodeID:   planNodeID,
		Resource: "installer image",
		Action:   "run",
		Text:     "on " + hostnameList,
	})
	defer func() { endStep(runError) }()
	createdJob, err := dockerClient.API().ServiceCreate(ctx, client.ServiceCreateOptions{
		Spec: swarm.ServiceSpec{
			Annotations: swarm.Annotations{
				Name:   jobName,
				Labels: map[string]string{labels.RunStack: cluster.stackName},
			},
			Mode: swarm.ServiceMode{GlobalJob: &swarm.GlobalJob{}},
			TaskTemplate: swarm.TaskSpec{
				ContainerSpec: &swarm.ContainerSpec{
					Image:   gillImage,
					Command: []string{contract.GillBinary, contract.NodeCommand},
					Args:    arguments,
					Env:     []string{contract.NodeIDEnv + "={{.Node.ID}}"},
					Mounts: []mount.Mount{
						{
							Type:   mount.TypeBind,
							Source: cmp.Or(cluster.endpoint.Socket, target.DockerSocket),
							Target: target.DockerSocket,
						},
					},
				},
				// Without this condition, Swarm runs a failed task again.
				RestartPolicy: &swarm.RestartPolicy{Condition: swarm.RestartPolicyConditionNone},
				// Docker may not be able to read the logs of another driver.
				LogDriver: &swarm.Driver{Name: "json-file"},
			},
		},
		EncodedRegistryAuth: registryLogin,
	})
	if err != nil {
		return nil, fmt.Errorf("starting the job %s on nodes %s: %w", jobName, hostnameList, err)
	}
	// Deferred calls run in reverse order: the job is removed before the step ends,
	// so that the step reports a removal that failed. The job is also removed when
	// the command is interrupted.
	defer func() {
		removeError := cluster.removeNodeJob(context.WithoutCancel(ctx), jobName)
		runError = errors.Join(runError, removeError)
	}()

	if err := cluster.waitForNodeJob(ctx, createdJob.ID, hostnames); err != nil {
		return nil, err
	}
	var output bytes.Buffer
	if err := cluster.copyServiceLogs(ctx, &output, createdJob.ID, jobName, false, orchestrator.LogOptions{}); err != nil {
		return nil, err
	}

	// Each node prints its response on one line, among what gill may print besides.
	hostnamesWithoutResponse := maps.Clone(hostnames)
	for line := range bytes.Lines(output.Bytes()) {
		var response contract.NodeResponse
		if err := json.Unmarshal(line, &response); err != nil {
			continue
		}
		hostname, isExpected := hostnamesWithoutResponse[response.NodeID]
		if !isExpected {
			continue
		}
		delete(hostnamesWithoutResponse, response.NodeID)
		responses = append(responses, nodeResponse{
			NodeResponse: response,
			hostname:     hostname,
		})
	}
	if len(hostnamesWithoutResponse) > 0 {
		missingHostnameList := strings.Join(slices.Sorted(maps.Values(hostnamesWithoutResponse)), ", ")
		return nil, fmt.Errorf("the program that nemo runs on the nodes gave no result on %s: %s", missingHostnameList, bytes.TrimSpace(output.Bytes()))
	}
	return responses, nil
}

func (cluster *Orchestrator) removeNodeJob(ctx context.Context, jobName string) error {
	dockerClient, err := cluster.connect()
	if err != nil {
		return err
	}
	_, err = dockerClient.API().ServiceRemove(ctx, jobName, client.ServiceRemoveOptions{})
	if err == nil || docker.IsNotFound(err) {
		return nil
	}
	if docker.IsInUse(err) {
		return errdefs.Errorf(errdefs.ErrConflict, "service %s is in use: %w", jobName, err)
	}
	return fmt.Errorf("removing service %s: %w", jobName, err)
}

// waitForNodeJob waits until the task of each node has completed. It returns an
// error at the first task that fails, which Swarm does not run again, and as soon
// as a node can no longer complete its task.
func (cluster *Orchestrator) waitForNodeJob(ctx context.Context, jobID string, hostnames map[string]string) error {
	for {
		tasks, err := cluster.listSwarmTasks(ctx, client.Filters{}.Add("service", jobID))
		if err != nil {
			return err
		}
		swarmNodes, err := cluster.listSwarmNodes(ctx)
		if err != nil {
			return err
		}

		isTaskComplete := map[string]bool{}
		isTaskInProgress := map[string]bool{}
		for _, task := range tasks {
			switch task.Status.State {
			case swarm.TaskStateComplete:
				isTaskComplete[task.NodeID] = true
			case swarm.TaskStateFailed, swarm.TaskStateRejected:
				reason := cmp.Or(task.Status.Err, string(task.Status.State))
				return fmt.Errorf("the program that nemo runs on node %s failed: %s", hostnames[task.NodeID], reason)
			case swarm.TaskStateAssigned,
				swarm.TaskStateAccepted,
				swarm.TaskStatePreparing,
				swarm.TaskStateReady,
				swarm.TaskStateStarting,
				swarm.TaskStateRunning:
				isTaskInProgress[task.NodeID] = true
			}
		}

		isJobComplete := true
		for swarmNodeID, hostname := range hostnames {
			if isTaskComplete[swarmNodeID] {
				continue
			}
			isJobComplete = false
			// The node is not in the list if it has left the Swarm.
			swarmNode := swarmNodes[swarmNodeID]
			if swarmNode.Status.State == swarm.NodeStateDown {
				return fmt.Errorf("node %s went down while nemo was working on it", hostname)
			}
			// A paused node completes the task that it has started. Swarm stops the
			// task of a drained node.
			isAvailable := swarmNode.Spec.Availability == swarm.NodeAvailabilityActive
			if !isAvailable && !isTaskInProgress[swarmNodeID] {
				return fmt.Errorf("node %s stopped accepting tasks while nemo was working on it", hostname)
			}
		}
		if isJobComplete {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pollInterval):
		}
	}
}
