package engine

import (
	"context"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/records"
)

// connectTargetIfNeeded connects the target of a command that runs installers, once the
// command has read its records and its bundles. If nothing needs the target, it returns an
// empty connection.
func (s *stackSession) connectTargetIfNeeded(ctx context.Context, request plan.Request, stackRecords *records.StackRecords, manifestBundles load.ManifestBundles) (targetConnection, error) {
	if s.orchestrator != nil {
		// Every installation needs the target if the installers run on it, or if it is a
		// cluster, because an installation is then always recorded on its target. Only the
		// Docker target of installers that run elsewhere may not be needed.
		mayNotBeNeeded := s.driver.Capabilities().RunsOutsideTarget && s.orchestrator.Capabilities().HasDocker
		if !mayNotBeNeeded {
			return s.connectTarget(ctx, s.manifest.Name)
		}
		// Without records, only the target can tell that the stack to uninstall is there.
		if request.Direction == plan.DirectionDown && stackRecords == nil {
			return s.connectTarget(ctx, s.manifest.Name)
		}
	}

	subject, mustConnect := s.mustConnectTarget(request, stackRecords, manifestBundles)
	if !mustConnect {
		return targetConnection{}, nil
	}
	return s.connectTarget(ctx, subject)
}
