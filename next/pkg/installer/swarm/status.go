package swarm

import (
	"context"

	"github.com/moby/moby/api/types/swarm"

	"github.com/sntns/nemo/next/pkg/installer"
	"github.com/sntns/nemo/next/pkg/status"
)

// Status compares the services of the installation with its project.
func (d *Deployer) Status(ctx context.Context, project *installer.Project) (status.Report, error) {
	specs, err := newInstallationSpecs(project)
	if err != nil {
		return status.Report{}, err
	}
	networkIDs, err := d.listNetworkIDs(ctx, project)
	if err != nil {
		return status.Report{}, err
	}
	existingServices, err := d.listServicesByName(ctx, project)
	if err != nil {
		return status.Report{}, err
	}

	report := status.Report{
		Status:     status.Ready,
		Components: map[string]status.Report{},
	}
	for serviceName := range specs.services {
		serviceReport := status.Report{Status: status.Failed, Message: "missing"}
		existingService, exists := existingServices[serviceName]
		if exists {
			serviceReport, err = d.getServiceReport(ctx, specs, serviceName, existingService, networkIDs)
			if err != nil {
				return status.Report{}, err
			}
		}
		report.Components[serviceName] = serviceReport
		report.Status = status.WorstState(report.Status, serviceReport.Status)
	}
	return report, nil
}

func (d *Deployer) getServiceReport(ctx context.Context, specs installationSpecs, serviceName string, existingService swarm.Service, networkIDs map[string]string) (status.Report, error) {
	changedField := findChangedField(specs, serviceName, existingService.Spec, networkIDs)
	if changedField != "" {
		return status.Report{Status: status.Failed, Message: changedField + " changed outside nemo"}, nil
	}
	tasks, err := d.listCurrentTasks(ctx, existingService.ID)
	if err != nil {
		return status.Report{}, err
	}
	// The service has the spec of this project. If Swarm rolled an update back, it
	// was that of another project: it does not matter here.
	progress := getServiceProgress(existingService, tasks, serviceUpdate{})
	if progress.outcome == outcomeReady {
		return status.Report{Status: status.Ready}, nil
	}
	// Swarm never continues an update that it paused: the service stays as it is.
	isUpdatePaused := existingService.UpdateStatus != nil && existingService.UpdateStatus.State == swarm.UpdateStatePaused
	if progress.outcome == outcomeInProgress && !isUpdatePaused {
		return status.Report{Status: status.Pending, Message: progress.formatTaskCountAndPhase()}, nil
	}
	failure := d.explainTaskFailure(ctx, tasks, progress.formatTaskCount())
	return status.Report{Status: status.Failed, Message: failure.Error()}, nil
}
