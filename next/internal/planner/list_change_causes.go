package planner

import (
	"maps"
	"slices"
	"strings"

	"github.com/sntns/nemo/next/pkg/contract"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/records"
)

// shortBundleDigestLength is how much of the digest of a bundle a person is shown.
const shortBundleDigestLength = 12

// listChangeCauses returns what differs between an installation of the manifest and
// its last run: the bundle, the parameters, the credentials, the dependencies, then
// the networks and the volumes.
func listChangeCauses(desiredInstallation DesiredInstallation, recordedInstallation *records.Installation) []plan.Cause {
	var causes []plan.Cause
	if desiredInstallation.Bundle.Digest != recordedInstallation.Bundle.Digest {
		cause := plan.Cause{
			Code: plan.CauseBundleChanged,
			From: recordedInstallation.Bundle.Version,
			To:   desiredInstallation.Bundle.Version,
		}
		if cause.From == cause.To {
			cause.From = shortenBundleDigest(recordedInstallation.Bundle.Digest)
			cause.To = shortenBundleDigest(desiredInstallation.Bundle.Digest)
		}
		causes = append(causes, cause)
	}
	causes = append(causes, listParameterCauses(desiredInstallation, recordedInstallation)...)
	causes = append(causes, listCredentialCauses(desiredInstallation, recordedInstallation)...)
	for _, alias := range slices.Sorted(maps.Keys(desiredInstallation.Dependencies)) {
		formerDependency, isRecorded := recordedInstallation.Dependencies[alias]
		if isRecorded && formerDependency != desiredInstallation.Dependencies[alias] {
			causes = append(causes, plan.Cause{
				Code:    plan.CauseDependencyChanged,
				Subject: alias,
				From:    formerDependency,
				To:      desiredInstallation.Dependencies[alias],
			})
		}
	}
	for _, nodeID := range slices.Sorted(maps.Keys(desiredInstallation.ObjectIDs)) {
		objectID := desiredInstallation.ObjectIDs[nodeID]
		if objectID == "" || objectID != recordedInstallation.Inputs.ObjectIDs[nodeID] {
			causes = append(causes, plan.Cause{
				Code:    plan.CauseObjectChanged,
				Subject: strings.Replace(nodeID, ":", " ", 1),
			})
		}
	}
	return causes
}

// listParameterCauses returns the parameters that differ from those of the last run.
func listParameterCauses(desiredInstallation DesiredInstallation, recordedInstallation *records.Installation) []plan.Cause {
	recordedParameters := recordedInstallation.Inputs.Parameters
	var changedParameters []string
	for parameterName, parameter := range desiredInstallation.Parameters {
		recordedParameter, isRecorded := recordedParameters[parameterName]
		if !isRecorded || !parameter.Equal(recordedParameter) {
			changedParameters = append(changedParameters, parameterName)
		}
	}
	for parameterName := range recordedParameters {
		_, isGiven := desiredInstallation.Parameters[parameterName]
		if !isGiven {
			changedParameters = append(changedParameters, parameterName)
		}
	}
	slices.Sort(changedParameters)

	var causes []plan.Cause
	for _, parameterName := range changedParameters {
		// Only a parameter that both actions take can be compared.
		actions := desiredInstallation.ParametersApplyTo[parameterName]
		if len(actions) > 0 && (!slices.Contains(actions, recordedInstallation.LastAppliedRun.Action) || !slices.Contains(actions, string(plan.ActionUpgrade))) {
			continue
		}
		// The value of such a parameter is an output of the same bundle, which each run
		// changes.
		_, isOwnOutput := desiredInstallation.OutputSources[parameterName]
		if isOwnOutput {
			continue
		}
		if parameterName == contract.ParameterOverride {
			causes = append(causes, plan.Cause{Code: plan.CauseOverrideChanged})
			continue
		}

		cause := plan.Cause{
			Code:    plan.CauseParameterChanged,
			Subject: parameterName,
		}
		formerParameter := recordedParameters[parameterName]
		parameter := desiredInstallation.Parameters[parameterName]
		isFormerSecret := formerParameter.Value == nil && formerParameter != (records.InputValue{})
		isSecret := parameter.Value == nil && parameter != (records.InputValue{})
		// If one of the values is a secret, the other may be the same one, in clear.
		if !isFormerSecret && !isSecret {
			if formerParameter.Value != nil {
				cause.From = string(*formerParameter.Value)
			}
			if parameter.Value != nil {
				cause.To = string(*parameter.Value)
			}
		}
		causes = append(causes, cause)
	}
	return causes
}

// listCredentialCauses returns the credentials that differ from those of the last
// run.
func listCredentialCauses(desiredInstallation DesiredInstallation, recordedInstallation *records.Installation) []plan.Cause {
	recordedCredentials := recordedInstallation.Inputs.Credentials
	var changedCredentials []string
	for credentialName, credential := range desiredInstallation.Credentials {
		recordedCredential, isRecorded := recordedCredentials[credentialName]
		if !isRecorded || !credential.Equal(recordedCredential) {
			changedCredentials = append(changedCredentials, credentialName)
		}
	}
	for credentialName := range recordedCredentials {
		_, isGiven := desiredInstallation.Credentials[credentialName]
		if !isGiven {
			changedCredentials = append(changedCredentials, credentialName)
		}
	}
	slices.Sort(changedCredentials)

	var causes []plan.Cause
	for _, credentialName := range changedCredentials {
		// Only a credential that both actions take can be compared.
		actions := desiredInstallation.CredentialsApplyTo[credentialName]
		if len(actions) > 0 && (!slices.Contains(actions, recordedInstallation.LastAppliedRun.Action) || !slices.Contains(actions, string(plan.ActionUpgrade))) {
			continue
		}
		causes = append(causes, plan.Cause{
			Code:    plan.CauseCredentialChanged,
			Subject: credentialName,
		})
	}
	return causes
}

// shortenBundleDigest returns the start of the digest of a bundle, for a person:
// sha256:0123456789ab.
func shortenBundleDigest(digest string) string {
	algorithm, hexDigest, ok := strings.Cut(digest, ":")
	if !ok || len(hexDigest) <= shortBundleDigestLength {
		return digest
	}
	return algorithm + ":" + hexDigest[:shortBundleDigestLength]
}
