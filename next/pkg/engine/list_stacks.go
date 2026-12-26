package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/sntns/nemo/next/internal/sanitize"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/records"
)

// StackInfo is a stack whose records are in the home.
type StackInfo struct {
	Name string `json:"name"`
	// Target is the target of the stack. It is empty if the stack needs none.
	Target records.TargetID `json:"target,omitzero"`
	// Error is why the records cannot be read. The other fields are then empty, except
	// Name and Records.
	Error         string            `json:"error,omitempty"`
	Records       RecordsInfo       `json:"records"`
	Serial        int64             `json:"serial"`
	LastOperation records.Operation `json:"lastOperation"`
	Installations int               `json:"installations"`
	Updated       time.Time         `json:"updated"`
}

// ListStacks returns the stacks whose records are in the home, once for each target of a
// stack. If the records of a stack cannot be read, its StackInfo has the error.
func (e *Engine) ListStacks(ctx context.Context) (_ []StackInfo, err error) {
	defer sanitizeError(&err)
	if e.home == "" {
		return nil, errdefs.Errorf(errdefs.ErrInvalid, "cannot list the stacks: nemo has no folder for their records (NEMO_HOME)")
	}
	homeEntries, err := os.ReadDir(e.home)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	var stackInfos []StackInfo
	for _, homeEntry := range homeEntries {
		stackName := homeEntry.Name()
		if !homeEntry.IsDir() || manifest.ValidateStackName(stackName) != nil {
			continue
		}
		if _, err := os.Stat(filepath.Join(e.home, stackName, "records")); err != nil {
			continue
		}
		stackRecords, recordsInfo, err := e.GetRecords(ctx, Stack{Name: stackName})
		if err != nil {
			stackInfos = append(stackInfos, StackInfo{
				Name:    stackName,
				Error:   sanitize.Text(err.Error()),
				Records: recordsInfo,
			})
			continue
		}
		if stackRecords == nil {
			continue
		}

		targetIDs := stackRecords.ListTargets()
		if len(targetIDs) == 0 {
			targetIDs = []records.TargetID{{}}
		}
		for _, targetID := range targetIDs {
			if targetID.IsZero() && len(targetIDs) > 1 {
				continue // an installation that is on no target is already counted with each target
			}
			stackRecords.SelectTarget(targetID)
			installedCount := 0
			for _, installation := range stackRecords.Installations {
				if installation.Installed {
					installedCount++
				}
			}
			stackInfos = append(stackInfos, StackInfo{
				Name:          stackName,
				Target:        targetID,
				Records:       recordsInfo,
				Serial:        stackRecords.Serial,
				LastOperation: stackRecords.LastOperation,
				Installations: installedCount,
				Updated:       stackRecords.LastOperation.Time,
			})
		}
	}
	return stackInfos, nil
}
