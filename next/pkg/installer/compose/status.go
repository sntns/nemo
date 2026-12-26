package compose

import (
	"context"
	"fmt"

	"github.com/moby/moby/api/types/container"

	"github.com/sntns/nemo/next/pkg/installer"
	"github.com/sntns/nemo/next/pkg/installer/compose/convert"
	"github.com/sntns/nemo/next/pkg/status"
)

// Status compares the containers of the installation with its project.
func (d *Deployer) Status(ctx context.Context, project *installer.Project) (status.Report, error) {
	specs, err := newInstallationSpecs(project)
	if err != nil {
		return status.Report{}, err
	}
	networkIDs, err := d.listNetworkIDs(ctx)
	if err != nil {
		return status.Report{}, err
	}
	existingContainers, err := d.listContainersByService(ctx, project)
	if err != nil {
		return status.Report{}, err
	}

	report := status.Report{
		Status:     status.Ready,
		Components: map[string]status.Report{},
	}
	for serviceName, serviceSpec := range specs.services {
		serviceReport, err := d.getServiceReport(ctx, serviceSpec, existingContainers[serviceName], networkIDs)
		if err != nil {
			return status.Report{}, err
		}
		report.Components[serviceName] = serviceReport
		report.Status = status.WorstState(report.Status, serviceReport.Status)
	}
	return report, nil
}

func (d *Deployer) getServiceReport(ctx context.Context, serviceSpec *convert.ServiceSpec, containers []container.Summary, networkIDs map[string]string) (status.Report, error) {
	if len(containers) == 0 && serviceSpec.Replicas > 0 {
		return status.Report{Status: status.Failed, Message: "missing"}, nil
	}

	readyContainers := 0
	containersStatus := status.Pending
	reason := ""
	for _, containerSummary := range containers {
		if !isCreatedFromSpec(serviceSpec, containerSummary) {
			return status.Report{Status: status.Failed, Message: "a container was not created from this version of the bundle"}, nil
		}
		detachedNetwork := findDetachedNetwork(serviceSpec, containerSummary, networkIDs)
		if detachedNetwork != "" {
			return status.Report{Status: status.Failed, Message: "disconnected from network " + detachedNetwork}, nil
		}
		inspectedContainer, err := d.dockerClient.ContainerInspect(ctx, containerSummary.ID)
		if err != nil {
			return status.Report{}, err
		}
		isReached, err := isConditionReached(inspectedContainer.State, serviceSpec.Condition)
		if err != nil {
			containersStatus = status.Failed
			reason = ": " + d.explainContainerFailure(ctx, err, inspectedContainer).Error()
		} else if isReached {
			readyContainers++
		} else if inspectedContainer.State.Restarting {
			exitError := fmt.Errorf("exited with code %d", inspectedContainer.State.ExitCode)
			reason = ": restarting, " + d.explainContainerFailure(ctx, exitError, inspectedContainer).Error()
		}
	}

	if readyContainers == serviceSpec.Replicas {
		return status.Report{Status: status.Ready}, nil
	}
	if len(containers) != serviceSpec.Replicas {
		containersStatus = status.Failed
	}
	return status.Report{
		Status:  containersStatus,
		Message: fmt.Sprintf("%d/%d %s%s", readyContainers, serviceSpec.Replicas, serviceSpec.Condition, reason),
	}, nil
}
