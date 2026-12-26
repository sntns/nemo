package compose

import (
	"cmp"
	"context"
	"slices"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/docker"
	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/orchestrator"
)

// ListServices groups the containers of the stack by service. Docker does not
// know how many containers a service must have, so the existing ones are
// counted.
func (compose *Orchestrator) ListServices(ctx context.Context) ([]orchestrator.Service, error) {
	dockerClient, err := compose.connect()
	if err != nil {
		return nil, err
	}
	containers, err := compose.listContainers(ctx, compose.stackLabelFilter())
	if err != nil {
		return nil, err
	}
	var services []orchestrator.Service
	// The first container that is not ready decides the state of its service.
	isStateFinal := false
	for _, summary := range containers {
		state := string(summary.State)
		isReady := summary.State == container.StateRunning
		hasHealthcheck := summary.Health != nil && summary.Health.Status != "" && summary.Health.Status != container.NoHealthcheck
		if summary.State == container.StateRunning && hasHealthcheck {
			state = string(summary.Health.Status)
			isReady = summary.Health.Status == container.Healthy
		}
		if summary.State == container.StateExited {
			inspectedContainer, err := dockerClient.ContainerInspect(ctx, summary.ID)
			switch {
			case docker.IsNotFound(err):
				state = string(container.StateRemoving)
			case err != nil:
				return nil, err
			default:
				// A container that succeeded and that Docker does not start again
				// belongs to a job, which is done.
				restartPolicy := inspectedContainer.HostConfig.RestartPolicy
				mustRestart := restartPolicy.IsAlways() || restartPolicy.IsUnlessStopped()
				isReady = inspectedContainer.State.ExitCode == 0 && !mustRestart
			}
		}

		// listContainers sorts by service, so the containers of a service follow each
		// other.
		installation := summary.Labels[labels.Installation]
		serviceName := cmp.Or(summary.Labels[labels.Service], getContainerName(summary))
		lastIndex := len(services) - 1
		if lastIndex < 0 || services[lastIndex].Installation != installation || services[lastIndex].Name != serviceName {
			services = append(services, orchestrator.Service{
				Installation: installation,
				Name:         serviceName,
			})
			isStateFinal = false
		}
		service := &services[len(services)-1]
		service.Desired++
		if isReady {
			service.Running++
		}
		if !isStateFinal {
			service.State = state
			isStateFinal = !isReady
		}
	}
	return services, nil
}

// listContainers returns the containers that the filters select, sorted by
// installation, by service, then by name.
func (compose *Orchestrator) listContainers(ctx context.Context, filters client.Filters) ([]container.Summary, error) {
	dockerClient, err := compose.connect()
	if err != nil {
		return nil, err
	}
	containers, err := dockerClient.ContainerList(ctx, filters)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(containers, func(a, b container.Summary) int {
		return cmp.Or(
			cmp.Compare(a.Labels[labels.Installation], b.Labels[labels.Installation]),
			cmp.Compare(a.Labels[labels.Service], b.Labels[labels.Service]),
			cmp.Compare(getContainerName(a), getContainerName(b)),
		)
	})
	return containers, nil
}
