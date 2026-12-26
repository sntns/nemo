package operation

import (
	"context"
	"path"
	"strings"

	"github.com/sntns/nemo/next/internal/inputs"
	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/cnab"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/status"
)

// BuildCustomOperation returns the operation of a custom action of a bundle. Its error says
// what the action needs. As CNAB requires, a stateless action needs no credential, and
// receives those that can be read; an action that modifies nothing creates no new revision.
func (b Builder) BuildCustomOperation(ctx context.Context, inputResolver inputs.Resolver, stackRecords *records.StackRecords, installation load.Installation, action string) (driver.Operation, error) {
	bundle := installation.Bundle
	document := bundle.Document
	isStateless := document.Actions[action].Stateless
	if isStateless {
		var readableCredentials []manifest.Credential
		for _, credential := range installation.ManifestInstallation.Credentials {
			_, isDeclared := document.Credentials[credential.Name]
			if !isDeclared {
				continue
			}
			_, err := inputResolver.Sources.Resolve(credential.Source.Key, credential.Source.Value)
			if err != nil {
				continue
			}
			readableCredentials = append(readableCredentials, credential)
		}
		installation.ManifestInstallation.Credentials = readableCredentials
	}

	resolvedInputs, err := inputResolver.ResolveInputs(stackRecords, installation, action)
	if err != nil {
		return driver.Operation{}, errdefs.Errorf(errdefs.ErrPrecondition, "%s", strings.TrimPrefix(err.Error(), installation.ManifestInstallation.Name+": "))
	}
	if len(resolvedInputs.MissingCredentials) > 0 && !isStateless {
		return driver.Operation{}, errdefs.Errorf(errdefs.ErrPrecondition, "required credentials were not provided: %s", strings.Join(resolvedInputs.MissingCredentials, ", "))
	}
	for _, parameterName := range resolvedInputs.UnknownParameters {
		dependencyName := resolvedInputs.DependencySources[parameterName]
		invalidReason := resolvedInputs.InvalidOutputs[parameterName]
		if invalidReason != "" {
			return driver.Operation{}, errdefs.Errorf(errdefs.ErrPrecondition, "parameter %s takes an output of %s, which is not valid: %s", parameterName, dependencyName, invalidReason)
		}
		if document.Parameters[parameterName].Required {
			return driver.Operation{}, errdefs.Errorf(errdefs.ErrPrecondition, "parameter %s takes an output of %s, but this output is not in the records", parameterName, dependencyName)
		}
	}

	operation, err := b.BuildOperation(ctx, resolvedInputs, false)
	if err != nil {
		return driver.Operation{}, err
	}

	var recordedInstallation *records.Installation
	if stackRecords != nil {
		recordedInstallation = stackRecords.Installations[operation.Installation]
	}
	// The action may print the outputs of the former runs: the event bus masks those that
	// are secret. BuildOperation has registered the run already, with the secrets that the
	// action is given: this adds the secret outputs.
	var secretOutputs [][]byte
	if recordedInstallation != nil {
		for outputName, output := range recordedInstallation.Outputs {
			definition := document.Definitions[document.Outputs[outputName].Definition]
			isSecret := definition != nil && definition.WriteOnly != nil && *definition.WriteOnly
			if isSecret && output.Value != nil {
				secretOutputs = append(secretOutputs, []byte(*output.Value))
			}
		}
	}
	b.Events.RegisterRun(operation.RunID, EventNodeID(operation.Installation, action), secretOutputs)

	if bundle.IsModifyingAction(action) {
		return operation, nil
	}
	_, isStatusDeclared := operation.Outputs[status.Output]
	if status.IsStatusAction(action) && !isStatusDeclared {
		operation.Outputs[status.Output] = path.Join(cnab.OutputsDirectory, status.Output)
	}
	delete(operation.Environment, "CNAB_REVISION")
	if recordedInstallation != nil {
		operation.Environment["CNAB_REVISION"] = recordedInstallation.LastRun().ID
	}
	return operation, nil
}
