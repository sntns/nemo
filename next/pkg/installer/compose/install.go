package compose

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/moby/moby/api/types/container"
	"golang.org/x/sync/errgroup"

	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/installer"
	"github.com/sntns/nemo/next/pkg/installer/compose/convert"
)

// installState is what convergeService needs to know about the installation and
// about the target.
type installState struct {
	specs installationSpecs
	// networkIDs has the ID of each network of the target, by its name.
	networkIDs map[string]string
	// existingContainers has the containers that each service had before the
	// install.
	existingContainers map[string][]container.Summary
	// updatedImages has the names of the images that the pull has changed.
	updatedImages map[string]bool
	// firstContainerIDs has the first container of each service installed so far.
	firstContainerIDs map[string]string
}

// containerStateOrder lists the states of a container. When two containers have
// the same number, convergeService keeps the one whose state comes first.
var containerStateOrder = []container.ContainerState{
	container.StateRunning,
	container.StateRestarting,
	container.StateRemoving,
	container.StatePaused,
	container.StateExited,
	container.StateDead,
	container.StateCreated,
}

// serviceContainer is a container that a service has after its install.
type serviceContainer struct {
	id string
	// hasChanged is true if this install created or started the container.
	hasChanged bool
}

// Install brings the containers of the installation to the state of the
// project. It works in this order:
//   - it checks the volumes and the networks, and pulls the images, before it
//     changes any container;
//   - it removes the services that the project does not have any more, as docker
//     compose does, because a new service may need their port or their name;
//   - it creates the volumes and the networks, and creates again a network whose
//     declaration changed;
//   - it creates or updates the containers level by level. The services of a
//     level must be up before the next level starts;
//   - it removes the former networks.
func (d *Deployer) Install(ctx context.Context, project *installer.Project) error {
	validateProject(project.Compose).EmitWarnings(d.events)
	specs, err := newInstallationSpecs(project)
	if err != nil {
		return err
	}
	if err := d.checkExternalVolumes(ctx, project); err != nil {
		return err
	}
	if err := d.checkNetworks(ctx, project, specs.networks); err != nil {
		return err
	}
	if err := d.checkVolumes(ctx, project, specs.volumes); err != nil {
		return err
	}
	updatedImages, err := d.pullImages(ctx, project)
	if err != nil {
		return err
	}

	existingContainers, err := d.listContainersByService(ctx, project)
	if err != nil {
		return err
	}
	droppedContainers := map[string][]container.Summary{}
	for serviceName, containers := range existingContainers {
		_, isDeclared := specs.services[serviceName]
		if !isDeclared {
			droppedContainers[serviceName] = containers
		}
	}
	if err := d.removeServices(ctx, project, droppedContainers); err != nil {
		return err
	}

	if err := d.createStackVolumeDirectories(ctx, project); err != nil {
		return err
	}
	if err := d.createVolumes(ctx, project, specs.volumes); err != nil {
		return err
	}
	if err := d.createNetworks(ctx, project, specs.networks); err != nil {
		return err
	}
	// createNetworks may have taken containers off a network: list them again.
	existingContainers, err = d.listContainersByService(ctx, project)
	if err != nil {
		return err
	}
	networkIDs, err := d.listNetworkIDs(ctx)
	if err != nil {
		return err
	}

	state := installState{
		specs:              specs,
		networkIDs:         networkIDs,
		existingContainers: existingContainers,
		updatedImages:      updatedImages,
		firstContainerIDs:  map[string]string{},
	}
	for _, serviceLevel := range project.ServiceLevels {
		levelCtx, cancelLevel := context.WithCancel(ctx)
		waitGroup, waitCtx := errgroup.WithContext(levelCtx)
		for _, serviceName := range serviceLevel {
			serviceSpec := specs.services[serviceName]
			serviceContainers, err := d.convergeService(ctx, project, serviceName, state)
			if err != nil {
				d.emitStep(formatServiceResource(serviceName, serviceSpec.IsJob), event.StatusFromError(err), err.Error())
				// Stop waiting for the other services of the level. If one of them
				// had already failed, its error is the first one.
				cancelLevel()
				waitErr := waitGroup.Wait()
				if waitErr != nil && !errors.Is(waitErr, context.Canceled) {
					return waitErr
				}
				return fmt.Errorf("%s: %w", formatServiceName(serviceName, serviceSpec.IsJob), err)
			}
			if len(serviceContainers) > 0 {
				state.firstContainerIDs[serviceName] = serviceContainers[0].id
			}

			// The containers above the number of replicas were removed.
			hasChanged := len(existingContainers[serviceName]) > serviceSpec.Replicas
			for _, serviceContainer := range serviceContainers {
				if serviceContainer.hasChanged {
					hasChanged = true
				}
			}
			waitGroup.Go(func() error {
				return d.waitForService(waitCtx, serviceSpec, serviceContainers, hasChanged)
			})
		}
		err := waitGroup.Wait()
		cancelLevel()
		if err != nil {
			return err
		}
	}
	return d.removeNetworks(ctx, project, specs.networks)
}

// convergeService brings the containers of a service to its spec, one container
// for each replica:
//   - a container that no replica needs is removed;
//   - a replica that has no container gets a new one;
//   - a container that was not created from the spec, or that cannot start as it
//     is, is replaced (mustRecreateContainer);
//   - a container that is stopped is started;
//   - any other container stays as it is.
//
// It returns the containers in the order of their number.
func (d *Deployer) convergeService(ctx context.Context, project *installer.Project, serviceName string, state installState) ([]serviceContainer, error) {
	serviceSpec := state.specs.services[serviceName]
	serviceConfig := project.Compose.Services[serviceName]
	existingContainers := slices.Clone(state.existingContainers[serviceName])

	// Replace the names of the containers whose namespaces or volumes this service
	// uses by their IDs. The names would become those of other containers.
	resolvedHost := resolveContainerNames(project, serviceSpec.Host, state.firstContainerIDs)
	mustRecreateAll := project.ForceRecreate || state.updatedImages[serviceConfig.Image]
	if !mustRecreateAll {
		isContainerReplaced, err := d.isSharedContainerReplaced(ctx, existingContainers, serviceSpec.Host, resolvedHost)
		if err != nil {
			return nil, err
		}
		mustRecreateAll = isContainerReplaced
	}
	resolvedSpec := *serviceSpec
	resolvedSpec.Host = resolvedHost
	serviceSpec = &resolvedSpec

	// Keep one container for each replica. An install that was stopped may have
	// left two containers with the same number: the new one, which never started,
	// and the one that it was going to replace. The first in containerStateOrder
	// is kept.
	slices.SortStableFunc(existingContainers, func(a, b container.Summary) int {
		return cmp.Compare(
			slices.Index(containerStateOrder, a.State),
			slices.Index(containerStateOrder, b.State),
		)
	})
	containersByNumber := map[int]container.Summary{}
	for _, existingContainer := range existingContainers {
		number, err := strconv.Atoi(existingContainer.Labels[convert.NumberLabel])
		if err != nil {
			// gill gives a number to every container: this one was changed.
			if err := d.removeContainer(ctx, existingContainer.ID, serviceSpec.IsJob); err != nil {
				return nil, err
			}
			continue
		}
		_, isNumberUsed := containersByNumber[number]
		if isNumberUsed || number > serviceSpec.Replicas {
			if err := d.removeContainer(ctx, existingContainer.ID, serviceSpec.IsJob); err != nil {
				return nil, err
			}
			continue
		}
		containersByNumber[number] = existingContainer
	}

	resource := formatServiceResource(serviceName, serviceSpec.IsJob)
	var serviceContainers []serviceContainer
	for number := 1; number <= serviceSpec.Replicas; number++ {
		existingContainer, exists := containersByNumber[number]
		if !exists {
			d.emitStep(resource, event.Working, "starting")
			containerName := convert.ContainerName(project.Compose.Name, serviceName, number)
			containerID, err := d.createContainer(ctx, project, serviceSpec, number, containerName, serviceSpec.Host.Mounts)
			if err != nil {
				return nil, err
			}
			if err := d.dockerClient.ContainerStart(ctx, containerID); err != nil {
				return nil, err
			}
			serviceContainers = append(serviceContainers, serviceContainer{id: containerID, hasChanged: true})
			continue
		}

		if mustRecreateAll || mustRecreateContainer(serviceSpec, existingContainer, state.networkIDs) {
			d.emitStep(resource, event.Working, "starting")
			containerID, err := d.recreateContainer(ctx, project, serviceSpec, number, existingContainer.ID)
			if err != nil {
				return nil, err
			}
			serviceContainers = append(serviceContainers, serviceContainer{id: containerID, hasChanged: true})
			continue
		}

		if existingContainer.State == container.StateExited {
			d.emitStep(resource, event.Working, "starting")
			if err := d.dockerClient.ContainerStart(ctx, existingContainer.ID); err != nil {
				return nil, err
			}
			serviceContainers = append(serviceContainers, serviceContainer{id: existingContainer.ID, hasChanged: true})
			continue
		}

		serviceContainers = append(serviceContainers, serviceContainer{id: existingContainer.ID, hasChanged: false})
	}
	return serviceContainers, nil
}

// mustRecreateContainer reports whether a container must be replaced: it was
// created from another spec, it lost a network, it is that of a job that has ended,
// or its state is one from which Docker does not start it again as it is.
func mustRecreateContainer(serviceSpec *convert.ServiceSpec, existingContainer container.Summary, networkIDs map[string]string) bool {
	if !isCreatedFromSpec(serviceSpec, existingContainer) {
		return true
	}
	if findDetachedNetwork(serviceSpec, existingContainer, networkIDs) != "" {
		return true
	}
	switch existingContainer.State {
	case container.StateRunning, container.StateRestarting:
		return false
	case container.StateExited:
		return serviceSpec.IsJob
	case container.StateCreated, container.StatePaused, container.StateDead, container.StateRemoving:
		return true
	default:
		return true // a state that this gill does not know
	}
}
