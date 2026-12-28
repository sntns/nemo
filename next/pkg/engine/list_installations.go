package engine

import (
	"cmp"
	"context"
	"maps"
	"slices"

	"github.com/sntns/nemo/next/internal/sanitize"
	"github.com/sntns/nemo/next/pkg/cnab"
	"github.com/sntns/nemo/next/pkg/contract"
	"github.com/sntns/nemo/next/pkg/records"
)

// InstallationInfo is what the records have of an installation on one target.
type InstallationInfo struct {
	Name string `json:"name"`
	// Target is empty if the bundle leaves nothing on a target.
	Target records.TargetID `json:"target,omitzero"`
	// Present is true if the target may have something of the installation. If it is false,
	// the records only have its history.
	Present bool `json:"present"`
	// Installed is true if the last install or upgrade succeeded.
	Installed bool              `json:"installed"`
	Bundle    records.BundleRef `json:"bundle,omitzero"`
	LastRun   records.Run       `json:"lastRun,omitzero"`
	// Parameters are those of the last install or upgrade.
	Parameters []InstallationValue `json:"parameters,omitempty"`
	// Credentials are the names of those of the last install or upgrade.
	Credentials []string `json:"credentials,omitempty"`
	// Dependencies has the installations that it depends on, by their alias in the bundle.
	Dependencies map[string]string   `json:"dependencies,omitempty"`
	Outputs      []InstallationValue `json:"outputs,omitempty"`
}

// InstallationValue is a parameter or an output of an installation.
type InstallationValue struct {
	Name string `json:"name"`
	// Value is nil if the records do not have it: a sensitive parameter, or an output that
	// no run could read.
	Value *records.Value `json:"value,omitempty"`
	// DisplayedValue is the value to show to the user: it is sanitized, and hidden if it is
	// sensitive.
	DisplayedValue string `json:"-"`
	Sensitive      bool   `json:"sensitive,omitempty"`
	// Outdated is true for an output that a later run may have changed, and whose new value
	// was lost.
	Outdated bool `json:"outdated,omitempty"`
}

// ListInstallations returns the installations of the records of a stack, on every target,
// by name. It does not connect to the targets. It returns nil if there are no records.
func (e *Engine) ListInstallations(ctx context.Context, stack Stack) (_ []InstallationInfo, err error) {
	defer sanitizeError(&err)
	openedStore, _, err := e.openRecords(stack)
	if err != nil {
		return nil, err
	}
	stackRecords, err := e.newRecordsStore(openedStore, stack.name(), nil).Load(ctx)
	if err != nil || stackRecords == nil {
		return nil, err
	}

	installationInfos := []InstallationInfo{}
	for _, installationName := range slices.Sorted(maps.Keys(stackRecords.Installations)) {
		installation := stackRecords.Installations[installationName]
		installationInfos = append(installationInfos, newInstallationInfo(stackRecords, installationName, installation))
	}
	for _, targetName := range slices.Sorted(maps.Keys(stackRecords.OtherTargets)) {
		targetRecords := stackRecords.OtherTargets[targetName]
		for _, installationName := range slices.Sorted(maps.Keys(targetRecords.Installations)) {
			installation := targetRecords.Installations[installationName]
			installationInfos = append(installationInfos, newInstallationInfo(stackRecords, installationName, installation))
		}
	}
	slices.SortStableFunc(installationInfos, func(a, b InstallationInfo) int {
		return cmp.Or(
			cmp.Compare(a.Name, b.Name),
			cmp.Compare(a.Target.String(), b.Target.String()),
		)
	})
	return sanitizeValue(installationInfos), nil
}

func newInstallationInfo(stackRecords *records.StackRecords, installationName string, installation *records.Installation) InstallationInfo {
	var parameters []InstallationValue
	for _, parameterName := range slices.Sorted(maps.Keys(installation.Inputs.Parameters)) {
		if slices.Contains(contract.ReservedParameters, parameterName) {
			continue // only nemo sets it
		}
		parameter := installation.Inputs.Parameters[parameterName]
		// The records never have the value of a sensitive parameter.
		value := InstallationValue{
			Name:           parameterName,
			Value:          parameter.Value,
			DisplayedValue: sensitiveText,
			Sensitive:      parameter.Value == nil,
		}
		if parameter.Value != nil {
			value.DisplayedValue = sanitize.Text(string(*parameter.Value))
		}
		parameters = append(parameters, value)
	}

	var credentials []string
	for _, credentialName := range slices.Sorted(maps.Keys(installation.Inputs.Credentials)) {
		if credentialName == contract.CredentialOverride {
			continue // only nemo sets it
		}
		credentials = append(credentials, credentialName)
	}

	// An output is hidden if its bundle cannot be read, or does not declare it: nothing says
	// that it is not sensitive.
	document, bundleError := cnab.UnmarshalBundle(stackRecords.Bundles[installation.Bundle.Digest])
	var outputs []InstallationValue
	for _, outputName := range slices.Sorted(maps.Keys(installation.Outputs)) {
		output := installation.Outputs[outputName]
		value := InstallationValue{
			Name:      outputName,
			Value:     output.Value,
			Sensitive: true,
			Outdated:  output.Value != nil && output.LostRunID != "",
		}
		if bundleOutput, isDeclared := document.Outputs[outputName]; bundleError == nil && isDeclared {
			value.Sensitive = isWriteOnly(document.Definitions[bundleOutput.Definition])
		}
		switch {
		case output.Value == nil:
			value.DisplayedValue = "(lost)"
		case value.Sensitive:
			value.DisplayedValue = sensitiveText
		default:
			value.DisplayedValue = sanitize.Text(string(*output.Value))
		}
		outputs = append(outputs, value)
	}

	return InstallationInfo{
		Name:         installationName,
		Target:       installation.TargetID(),
		Present:      installation.IsPresent(),
		Installed:    installation.Installed,
		Bundle:       installation.Bundle,
		LastRun:      installation.LastRun(),
		Parameters:   parameters,
		Credentials:  credentials,
		Dependencies: installation.Dependencies,
		Outputs:      outputs,
	}
}
