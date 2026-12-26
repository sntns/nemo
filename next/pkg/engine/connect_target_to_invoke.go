package engine

import (
	"context"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/internal/planner"
	"github.com/sntns/nemo/next/pkg/errdefs"
)

// connectTargetToInvoke refuses a target that does not take the installer of the
// installation. It first connects the target if the bundle accesses it, and if it is not
// connected yet: nothing in the records needed it, but this installation of the manifest
// does.
func (s *stackSession) connectTargetToInvoke(ctx context.Context, connection targetConnection, installation load.Installation) (targetConnection, error) {
	installationName := installation.ManifestInstallation.Name
	bundle := installation.Bundle
	if !bundle.MustAccessTarget() {
		return connection, nil
	}
	if connection.orchestrator == nil {
		newConnection, err := s.connectTarget(ctx, installationName)
		if err != nil {
			return targetConnection{}, err
		}
		connection = newConnection
	}
	unsupportedReason, detail := planner.CheckInstallerSupport(bundle.IsBuiltByNemo(), bundle.IsDockerRequired(), connection.targetID, connection.installerSupport())
	if unsupportedReason != "" {
		return targetConnection{}, errdefs.Diagnostics{{
			Severity: errdefs.SeverityError,
			Subject:  installationName,
			Kind:     errdefs.ErrUnsupported,
			Summary:  unsupportedReason,
			Detail:   detail,
		}}
	}
	return connection, nil
}
