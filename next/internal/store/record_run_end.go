package store

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/sntns/nemo/next/pkg/records"
)

// RunResult is how a run ended.
type RunResult struct {
	Status  records.RunStatus
	Message string
	// EndedAt is the time of the end; zero means now.
	EndedAt time.Time
	// Outputs are those that the installer wrote, even if it failed.
	Outputs     map[string][]byte
	LostOutputs []string
	// NeverStarted is true if the installer did not run: what is installed did not
	// change.
	NeverStarted bool
}

// RecordRunEnd records how the pending run ended, and returns the run as it is
// recorded: a run that lost an output is failed.
func (r *Recorder) RecordRunEnd(ctx context.Context, installationName string, result RunResult) (records.Run, error) {
	var run records.Run
	err := r.Update(ctx, func(stackRecords *records.StackRecords) {
		recordedInstallation := stackRecords.Installations[installationName]
		pendingRun := *recordedInstallation.PendingRun
		recordedInstallation.PendingRun = nil

		run = pendingRun.ToRun(result.Status)
		run.Message = result.Message
		run.Ended = result.EndedAt
		if run.Ended.IsZero() {
			run.Ended = r.now()
		}
		if len(result.LostOutputs) > 0 && !result.NeverStarted {
			failRunWithLostOutputs(&run, result.LostOutputs)
		}
		r.appendRun(recordedInstallation, run)
		if result.NeverStarted {
			return
		}

		if records.IsBuiltInAction(run.Action) {
			recordedInstallation.LastAppliedRun = run
			if pendingRun.LeavesNothingOnTarget {
				recordedInstallation.LastAppliedRun.Target = records.TargetID{}
			}
			recordedInstallation.Bundle = pendingRun.Bundle
		}
		// An uninstall keeps the inputs and the dependencies: it needs them if it has
		// to run again, and the volumes that remain were created with these secrets.
		if records.IsInstallOrUpgrade(run.Action) {
			recordedInstallation.PreviousImages = nil
			recordedInstallation.Inputs = pendingRun.Inputs
			recordedInstallation.Dependencies = pendingRun.Dependencies
		}
		if records.IsInstallOrUpgrade(run.Action) && run.Status == records.Succeeded {
			recordedInstallation.Installed = true
		}
		if run.Action == records.ActionUninstall && run.Status == records.Succeeded {
			recordedInstallation.Installed = false
		}
		recordOutputs(recordedInstallation, run, result, stackRecords.Bundles[run.Digest])
	})
	return run, err
}

// failRunWithLostOutputs records as failed a run that succeeded and whose outputs were
// lost: the next run would start from old values. An uninstall stays succeeded, because
// nothing reads its outputs.
func failRunWithLostOutputs(run *records.Run, lostOutputs []string) {
	if run.Status == records.Succeeded && run.Action != records.ActionUninstall {
		run.Status = records.Failed
	}
	message := "outputs lost: " + strings.Join(slices.Sorted(slices.Values(lostOutputs)), ", ")
	if run.Status != records.Succeeded && run.Message != "" {
		message = run.Message + "; " + message
	}
	run.Message = message
}

// recordOutputs records the outputs that the run wrote and those that it lost. It
// removes those that nothing gives any more: all of them after an uninstall, and
// after an install or an upgrade those that the bundle does not declare.
func recordOutputs(recordedInstallation *records.Installation, run records.Run, result RunResult, bundle []byte) {
	if !recordedInstallation.IsPresent() {
		recordedInstallation.Outputs = nil
		return
	}

	if records.IsInstallOrUpgrade(run.Action) && run.Status == records.Succeeded {
		var bundleDefinition struct {
			Outputs map[string]json.RawMessage `json:"outputs"`
		}
		// The records may not have the bundle of a recovered run. Every output is
		// kept then.
		isBundleReadable := json.Unmarshal(bundle, &bundleDefinition) == nil
		for outputName := range recordedInstallation.Outputs {
			if isBundleReadable && bundleDefinition.Outputs[outputName] == nil {
				delete(recordedInstallation.Outputs, outputName)
			}
		}
	}

	if recordedInstallation.Outputs == nil {
		recordedInstallation.Outputs = map[string]records.Output{}
	}
	for outputName, output := range result.Outputs {
		value := records.Value(output)
		recordedInstallation.Outputs[outputName] = records.Output{Value: &value, RunID: run.ID}
	}
	for _, outputName := range result.LostOutputs {
		output := recordedInstallation.Outputs[outputName]
		output.LostRunID = run.ID
		recordedInstallation.Outputs[outputName] = output
	}
}
