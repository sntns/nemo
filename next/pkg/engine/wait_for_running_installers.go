package engine

import (
	"context"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/records"
)

// waitForRunningInstallers waits for the installers that already run for these
// installations, or for any if none is named. It returns the records. If an
// installer was running, it reads them again, because the command that started the
// installer has recorded its end.
func (s *stackSession) waitForRunningInstallers(ctx context.Context, connection targetConnection, bundleLoader load.BundleLoader, stackRecords *records.StackRecords, installationNames []string) (*records.StackRecords, error) {
	// Waiting records nothing: it needs no recorder.
	recoverer := s.newRecoverer(connection, bundleLoader, nil)
	wasInstallerRunning, err := recoverer.WaitForRunningInstallers(ctx, installationNames, s.engine.lockTimeout)
	if err != nil {
		return nil, err
	}
	if !wasInstallerRunning {
		return stackRecords, nil
	}
	reloadedRecords, err := s.recordsStore.Load(ctx)
	if err != nil {
		return nil, err
	}
	reloadedRecords.SelectTarget(connection.targetID)
	return reloadedRecords, nil
}
