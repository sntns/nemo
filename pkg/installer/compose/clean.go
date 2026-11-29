package compose

import (
	"context"

	"github.com/sntns/nemo/pkg/installer"
	"github.com/sntns/nemo/pkg/progress"
)

// Clean cleans the Docker of the target, the one machine Compose runs on: its
// volumes are already gone with the uninstall.
func (orchestrator *Orchestrator) Clean(ctx context.Context, project *installer.Project, cleaning installer.Cleaning, purge bool, events progress.Sink) error {
	if cleaning.Empty() {
		return nil
	}
	cleaned, err := orchestrator.docker.Clean(ctx, cleaning)
	installer.ReportCleaned(events, cleaned)
	return err
}
