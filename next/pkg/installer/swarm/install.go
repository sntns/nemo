package swarm

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/client"
	"golang.org/x/sync/errgroup"

	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/installer"
	"github.com/sntns/nemo/next/pkg/labels"
)

// Swarm itself changes a service, for example while it updates its tasks. It then refuses
// an update that was made from the former version of the service, with
// outdatedVersionMessage. gill reads the service again and repeats the update.
const (
	serviceUpdateAttempts  = 10
	outdatedVersionMessage = "out of sequence"
)

// installState is what convergeService needs to know about the installation and
// about the target.
type installState struct {
	specs installationSpecs
	// networkIDs has the ID of each network of the target, by its name.
	networkIDs map[string]string
	// existingServices has the services that the installation had before the
	// install, by their name in the project.
	existingServices map[string]swarm.Service
}

// Install brings the services of the installation to the state of the project. It
// works in this order:
//   - it checks the networks and the volumes, before it changes anything. It
//     cannot check the external volumes, because they are on the nodes;
//   - it removes the services that the project does not have any more, as docker
//     stack deploy --prune does, because a new service may need their port;
//   - it creates the volumes, the networks, the configs and the secrets;
//   - it creates or updates the services level by level. The services of a level
//     must run before the next level starts, because Swarm ignores depends_on;
//   - it removes the former configs, secrets and networks.
func (d *Deployer) Install(ctx context.Context, project *installer.Project) error {
	validateProject(project.Compose).EmitWarnings(d.events)
	specs, err := newInstallationSpecs(project)
	if err != nil {
		return err
	}
	if err := d.checkNetworks(ctx, project, specs.networks); err != nil {
		return err
	}
	if err := d.checkVolumes(ctx, project, specs.volumes); err != nil {
		return err
	}

	existingServices, err := d.listServicesByName(ctx, project)
	if err != nil {
		return err
	}
	droppedServices := map[string]swarm.Service{}
	for serviceName, existingService := range existingServices {
		_, isDeclared := specs.services[serviceName]
		if !isDeclared {
			droppedServices[serviceName] = existingService
		}
	}
	if err := d.removeServices(ctx, project, droppedServices); err != nil {
		return err
	}

	if err := d.createStackVolumeDirectories(ctx, project); err != nil {
		return err
	}
	if err := d.createVolumes(ctx, project, specs.volumes); err != nil {
		return err
	}
	if err := d.createNetworks(ctx, specs.networks); err != nil {
		return err
	}
	networkIDs, err := d.listNetworkIDs(ctx, project)
	if err != nil {
		return err
	}
	configIDs, err := d.createConfigs(ctx, specs.configs)
	if err != nil {
		return err
	}
	secretIDs, err := d.createSecrets(ctx, specs.secrets)
	if err != nil {
		return err
	}

	// Complete the specs with what is not known before: the IDs of the configs and
	// of the secrets, and what is not part of the hash.
	for _, serviceSpec := range specs.services {
		for _, configReference := range serviceSpec.TaskTemplate.ContainerSpec.Configs {
			configReference.ConfigID = configIDs[configReference.ConfigName]
		}
		for _, secretReference := range serviceSpec.TaskTemplate.ContainerSpec.Secrets {
			secretReference.SecretID = secretIDs[secretReference.SecretName]
		}
		serviceSpec.Labels[labels.Revision] = project.Revision
		serviceSpec.Labels[labels.Version] = project.Version
	}

	state := installState{
		specs:            specs,
		networkIDs:       networkIDs,
		existingServices: existingServices,
	}
	for _, serviceLevel := range project.ServiceLevels {
		levelCtx, cancelLevel := context.WithCancel(ctx)
		waitGroup, waitCtx := errgroup.WithContext(levelCtx)
		for _, serviceName := range serviceLevel {
			serviceSpec := specs.services[serviceName]
			serviceID, update, err := d.convergeServiceWithRetries(ctx, project, serviceName, state)
			if err != nil {
				d.emitStep(formatServiceResource(serviceSpec), event.StatusFromError(err), err.Error())
				// Stop waiting for the other services of the level. If one of them
				// had already failed, its error is the first one.
				cancelLevel()
				waitErr := waitGroup.Wait()
				if waitErr != nil && !errors.Is(waitErr, context.Canceled) {
					return waitErr
				}
				return fmt.Errorf("%s: %w", formatServiceName(serviceSpec), err)
			}
			waitGroup.Go(func() error {
				return d.waitForService(waitCtx, serviceSpec, serviceID, update)
			})
		}
		err := waitGroup.Wait()
		cancelLevel()
		if err != nil {
			return err
		}
	}

	// No service uses the former configs and secrets any more.
	if err := d.removeConfigs(ctx, project, specs.configs); err != nil {
		return err
	}
	if err := d.removeSecrets(ctx, project, specs.secrets); err != nil {
		return err
	}
	return d.removeNetworks(ctx, project, specs.networks)
}

// convergeServiceWithRetries calls convergeService again if Swarm has changed the service
// since it was read.
func (d *Deployer) convergeServiceWithRetries(ctx context.Context, project *installer.Project, serviceName string, state installState) (serviceID string, update serviceUpdate, err error) {
	for range serviceUpdateAttempts {
		serviceID, update, err = d.convergeService(ctx, project, serviceName, state)
		if err == nil || !strings.Contains(err.Error(), outdatedVersionMessage) {
			return serviceID, update, err
		}
		existingServices, listError := d.listServicesByName(ctx, project)
		if listError != nil {
			return "", serviceUpdate{}, listError
		}
		state.existingServices = existingServices
	}
	return "", serviceUpdate{}, err
}

// convergeService brings a service to its spec:
//   - a service that does not exist is created;
//   - a service whose mode is another one is removed, then created: Swarm cannot
//     change the mode of a service;
//   - a service that is different from its spec is updated. Swarm decides which
//     tasks it restarts;
//   - a job, a service that Swarm has given up on, and every service if the user
//     asks for it, are updated and restarted, even if they are not different;
//   - any other service stays as it is. gill only sends the login of its registry.
//
// It returns the ID of the service, and what waitForService must know about the
// update.
func (d *Deployer) convergeService(ctx context.Context, project *installer.Project, serviceName string, state installState) (serviceID string, update serviceUpdate, err error) {
	serviceSpec := state.specs.services[serviceName]
	for _, configReference := range serviceSpec.TaskTemplate.ContainerSpec.Configs {
		if configReference.ConfigID == "" {
			return "", serviceUpdate{}, fmt.Errorf("config %s does not exist", configReference.ConfigName)
		}
	}
	for _, secretReference := range serviceSpec.TaskTemplate.ContainerSpec.Secrets {
		if secretReference.SecretID == "" {
			return "", serviceUpdate{}, fmt.Errorf("secret %s does not exist", secretReference.SecretName)
		}
	}
	login, err := project.Logins.EncodeLogin(serviceSpec.TaskTemplate.ContainerSpec.Image)
	if err != nil {
		return "", serviceUpdate{}, err
	}

	// Another mode
	existingService, exists := state.existingServices[serviceName]
	if exists && getServiceMode(existingService.Spec) != getServiceMode(*serviceSpec) {
		if err := d.removeServices(ctx, project, map[string]swarm.Service{serviceName: existingService}); err != nil {
			return "", serviceUpdate{}, err
		}
		exists = false
	}

	// No service
	resource := formatServiceResource(serviceSpec)
	if !exists {
		d.emitStep(resource, event.Working, "creating")
		createdService, err := d.dockerClient.API().ServiceCreate(ctx, client.ServiceCreateOptions{
			Spec:                *serviceSpec,
			EncodedRegistryAuth: login,
		})
		if err != nil {
			return "", serviceUpdate{}, err
		}
		return createdService.ID, serviceUpdate{hasChanged: true}, nil
	}

	// Is there something to do? When Swarm has given up on a service, only an
	// update starts it again.
	mustRestart := isJob(serviceSpec) || project.ForceRecreate
	if !mustRestart {
		currentTasks, err := d.listCurrentTasks(ctx, existingService.ID)
		if err != nil {
			return "", serviceUpdate{}, err
		}
		isUpdatePaused := existingService.UpdateStatus != nil && existingService.UpdateStatus.State == swarm.UpdateStatePaused
		mustRestart = isUpdatePaused || hasStoppedReplica(existingService.Spec.Mode, currentTasks)
	}
	mustUpdate := mustRestart ||
		existingService.Spec.Labels[labels.Hash] != serviceSpec.Labels[labels.Hash] ||
		findChangedField(state.specs, serviceName, existingService.Spec, state.networkIDs) != ""

	// Nothing to do
	if !mustUpdate {
		// An earlier gill may have been stopped while its update was running.
		if existingService.UpdateStatus != nil && existingService.UpdateStatus.State == swarm.UpdateStateUpdating {
			return existingService.ID, serviceUpdate{hasChanged: true}, nil
		}
		if login == "" {
			return existingService.ID, serviceUpdate{hasChanged: false}, nil
		}
		// The nodes pull the images with the last login that Swarm received.
		// Send the new login, as docker stack deploy does. It does not restart
		// a task that runs, and a task that could not pull tries again.
		_, err := d.dockerClient.API().ServiceUpdate(ctx, existingService.ID, client.ServiceUpdateOptions{
			Version:             existingService.Version,
			Spec:                existingService.Spec,
			EncodedRegistryAuth: login,
		})
		if err != nil {
			return "", serviceUpdate{}, err
		}
		return existingService.ID, serviceUpdate{hasChanged: false}, nil
	}

	// Update
	d.emitStep(resource, event.Working, "updating")
	update = serviceUpdate{
		hasChanged:   true,
		endedTaskIDs: map[string]bool{},
	}
	if existingService.UpdateStatus != nil && existingService.UpdateStatus.StartedAt != nil {
		update.previousStartedAt = *existingService.UpdateStatus.StartedAt
	}
	tasks, err := d.listTasks(ctx, existingService.ID)
	if err != nil {
		return "", serviceUpdate{}, err
	}
	for _, task := range tasks {
		if hasTaskEnded(task) {
			update.endedTaskIDs[task.ID] = true
		}
	}

	// Swarm restarts all the tasks when ForceUpdate changes.
	serviceSpec.TaskTemplate.ForceUpdate = existingService.Spec.TaskTemplate.ForceUpdate
	if mustRestart {
		serviceSpec.TaskTemplate.ForceUpdate++
	}
	_, err = d.dockerClient.API().ServiceUpdate(ctx, existingService.ID, client.ServiceUpdateOptions{
		Version:             existingService.Version,
		Spec:                *serviceSpec,
		EncodedRegistryAuth: login,
	})
	if err != nil {
		return "", serviceUpdate{}, err
	}
	return existingService.ID, update, nil
}

// getServiceMode returns the mode of a service, as compose names it.
func getServiceMode(serviceSpec swarm.ServiceSpec) string {
	if serviceSpec.Mode.Global != nil {
		return "global"
	}
	if serviceSpec.Mode.ReplicatedJob != nil {
		return "replicated-job"
	}
	if serviceSpec.Mode.GlobalJob != nil {
		return "global-job"
	}
	return "replicated"
}
