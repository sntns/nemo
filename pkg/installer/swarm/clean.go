package swarm

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/pkg/installer"
	"github.com/sntns/nemo/pkg/progress"
)

// dockerSocket is where the Docker of a machine listens, which gill cleans.
const dockerSocket = "/var/run/docker.sock"

// Clean runs gill clean on every machine of the swarm, as a global job of the
// installer's own image given the machine's Docker: what a machine holds, no
// manager reaches. A purge adds the installation's volumes, which Swarm
// created on each machine that ran a task, but those another installation
// holds. Each machine's outcome is an event; the job is removed once all
// ended.
func (orchestrator *Orchestrator) Clean(ctx context.Context, project *installer.Project, cleaning installer.Cleaning, purge bool, events progress.Sink) error {
	if purge {
		specs, err := build(project)
		if err != nil {
			return err
		}
		for _, spec := range specs.volumes {
			if !installer.HeldApart(project.Installation, spec.Labels, "volumes", spec.Name) {
				cleaning.Volumes = append(cleaning.Volumes, spec.Name)
			}
		}
		cleaning.VolumeLabels = installer.VolumeOwner(project.Installation)
		cleaning.Gone = installationLabels(project.Installation)
	}
	if cleaning.Empty() {
		return nil
	}

	spec := cleanJob(project, cleaning)
	if err := orchestrator.removeJob(ctx, spec.Name); err != nil {
		return err
	}
	registryAuth, err := project.RegistryAuth.For(project.InvocationImage)
	if err != nil {
		return err
	}
	id, err := orchestrator.docker.ServiceCreate(ctx, &spec, registryAuth)
	if err != nil {
		return err
	}
	defer func() { _ = orchestrator.removeJob(context.WithoutCancel(ctx), spec.Name) }()

	tasks, err := orchestrator.waitJob(ctx, id)
	if err != nil {
		return err
	}
	nodes, err := orchestrator.nodeNames(ctx)
	if err != nil {
		return err
	}
	var failures []string
	for _, task := range tasks {
		node := cmp.Or(nodes[task.NodeID], task.NodeID)
		if completed(task) {
			events.Emit(progress.Event{Group: "clean", Item: node, State: progress.Done, Message: "cleaned"})
			continue
		}
		reason := cmp.Or(task.Status.Err, string(task.Status.State))
		events.Emit(progress.Event{Group: "clean", Item: node, State: progress.Warning, Message: reason})
		failures = append(failures, node+": "+reason)
	}
	if len(failures) > 0 {
		return fmt.Errorf("cleaning failed on %s", strings.Join(failures, "; "))
	}
	return nil
}

// cleanJob is the global job that runs gill clean once on each machine.
func cleanJob(project *installer.Project, cleaning installer.Cleaning) swarm.ServiceSpec {
	installation := project.Installation
	return swarm.ServiceSpec{
		Annotations: swarm.Annotations{
			Name:   installation.Stack + "_" + strings.ReplaceAll(installation.Bundle, ".", "-") + "_clean",
			Labels: installationLabels(installation),
		},
		Mode: swarm.ServiceMode{GlobalJob: &swarm.GlobalJob{}},
		TaskTemplate: swarm.TaskSpec{
			ContainerSpec: &swarm.ContainerSpec{
				Image:   project.InvocationImage,
				Command: []string{"/cnab/app/run"},
				Args:    cleaning.Args(),
				Mounts:  []mount.Mount{{Type: mount.TypeBind, Source: dockerSocket, Target: dockerSocket}},
			},
			RestartPolicy: &swarm.RestartPolicy{Condition: swarm.RestartPolicyConditionNone},
		},
	}
}

// waitJob waits until every task of the job ended, and gives them.
func (orchestrator *Orchestrator) waitJob(ctx context.Context, id string) ([]swarm.Task, error) {
	for {
		tasks, err := orchestrator.docker.TaskList(ctx, client.Filters{}.Add("service", id))
		if err != nil {
			return nil, err
		}
		if len(tasks) > 0 && !slices.ContainsFunc(tasks, active) {
			return tasks, nil
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("waiting for the cleaning of the machines: %w", ctx.Err())
		case <-time.After(time.Second):
		}
	}
}

// removeJob removes the job of that name, one a previous cleaning left too.
func (orchestrator *Orchestrator) removeJob(ctx context.Context, name string) error {
	existing, err := orchestrator.docker.ServiceFind(ctx, name)
	if err != nil || existing == nil {
		return err
	}
	return orchestrator.docker.ServiceDelete(ctx, existing)
}

// nodeNames are the hostnames of the machines, by node ID.
func (orchestrator *Orchestrator) nodeNames(ctx context.Context) (map[string]string, error) {
	listed, err := orchestrator.docker.API().NodeList(ctx, client.NodeListOptions{})
	if err != nil {
		return nil, fmt.Errorf("listing the machines of the swarm: %w", err)
	}
	names := map[string]string{}
	for _, node := range listed.Items {
		names[node.ID] = node.Description.Hostname
	}
	return names, nil
}
