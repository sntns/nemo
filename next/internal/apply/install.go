package apply

import (
	"context"
	"fmt"
	"strings"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/records"
)

// installBundle runs the installer of an installation that is not installed. It
// returns true if the installer changed nothing. The inputs are resolved now and not
// before: they may be outputs that another node has just recorded.
func (e *planExecution) installBundle(ctx context.Context, node plan.Node) (bool, error) {
	stackRecords := e.Recorder.StackRecords()
	installation := e.manifestBundles.Installations[node.Name]
	bundle := installation.Bundle

	// Inputs
	resolvedInputs, err := e.InputResolver.ResolveInputs(stackRecords, installation, records.ActionInstall)
	if err != nil {
		return false, err
	}
	if len(resolvedInputs.MissingCredentials) > 0 {
		diagnostic := errdefs.NewErrorDiagnostic(node.Name, errdefs.ErrPrecondition, "required credentials were not provided: %s", strings.Join(resolvedInputs.MissingCredentials, ", ")).
			WithRemedy(errdefs.Remedy{
				Code:         errdefs.RemedyGiveCredential,
				Installation: node.Name,
				Inputs:       resolvedInputs.MissingCredentials,
			})
		return false, errdefs.Diagnostics{diagnostic}
	}
	if len(resolvedInputs.UnknownParameters) > 0 {
		missingOutputs := []string{}
		for _, parameterName := range resolvedInputs.UnknownParameters {
			missingOutput := fmt.Sprintf("parameter %s from an output of %s", parameterName, resolvedInputs.DependencySources[parameterName])
			invalidReason := resolvedInputs.InvalidOutputs[parameterName]
			if invalidReason != "" {
				missingOutput += ": " + invalidReason
			}
			missingOutputs = append(missingOutputs, missingOutput)
		}
		return false, errdefs.Diagnostics{
			errdefs.NewErrorDiagnostic(node.Name, errdefs.ErrPrecondition, "required values are missing after the dependencies ran: %s", strings.Join(missingOutputs, "; ")),
		}
	}
	resolvedInputs.RecordedInputs.ObjectIDs, err = e.findObjectIDs(ctx, bundle)
	if err != nil {
		return false, err
	}

	// Installer
	operation, err := e.OperationBuilder.BuildOperation(ctx, resolvedInputs, node.ForceRecreate)
	if err != nil {
		return false, err
	}
	pendingRun := records.PendingRun{
		ID:                    operation.RunID,
		Action:                records.ActionInstall,
		Bundle:                bundle.ToRecord(),
		Inputs:                resolvedInputs.RecordedInputs,
		Dependencies:          installation.Dependencies,
		Target:                e.TargetID,
		LeavesNothingOnTarget: e.IsDockerTarget && !bundle.MustAccessTarget(),
	}
	result, recordedRun, err := e.Runner.RunAndRecord(ctx, e.Recorder, operation, pendingRun, bundle.JSON, bundle.IsBuiltByNemo())
	if err != nil {
		return false, fmt.Errorf("%s: %w", node.Name, err)
	}
	if recordedRun.Status == records.Canceled && ctx.Err() != nil {
		return false, fmt.Errorf("%s: %w", node.Name, ctx.Err())
	}
	if recordedRun.Status != records.Succeeded {
		return false, installerError{
			installationName: node.Name,
			run:              recordedRun,
			reason:           result.Reason,
		}
	}
	return result.Unchanged, nil
}
